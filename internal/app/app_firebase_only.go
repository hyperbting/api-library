package app

import (
	"api-library/internal/account"
	"api-library/internal/adssv"
	"api-library/internal/apiinfo"
	"api-library/internal/auth"
	"api-library/internal/bond"
	"api-library/internal/config"
	"api-library/internal/gacha"
	"api-library/internal/gem"
	"api-library/internal/iap"
	"api-library/internal/item"
	"api-library/internal/news"
	"api-library/internal/pet"
	"api-library/internal/quest"
	"api-library/internal/redeem"
	"api-library/internal/save"
	"api-library/internal/user"
	"api-library/pkg/session"
	"context"
	"fmt"
	"log"
	"os"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/storage"
	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"github.com/gofiber/fiber/v3"
)

type FirebaseContainer struct {
	FbApp           *firebase.App
	StorageBucket   *storage.BucketHandle
	Firestore       *firestore.Client
	MessagingClient *messaging.Client

	// Verifies Firebase ID tokens (the game client always sends one, whatever app.auth is)
	FirebaseAuthMw fiber.Handler

	// Game services (nil when Firestore is disabled)
	QuestHdl  *quest.Handler
	NewsHdl   *news.Handler
	SaveHdl   *save.Handler
	RedeemHdl *redeem.Handler
	GemHdl    *gem.Handler
	GachaHdl  *gacha.Handler
	AdSsvHdl  *adssv.Handler // AdMob SSV callback; nil unless ADS_SSV_AD_UNITS is set
	IapHdl    *iap.Handler
	PetHdl    *pet.Handler
	PetAdmin  *pet.AdminHandler // add, remove and reset a player's pets (panel page Pets, Dev tab), recorded in the ledger
	BondHdl   *bond.Handler // pets' hearts; its player routes answer 503 when bond.enabled is off
	// What is running (version, build, revision, catalog versions) for the admin panel.
	InfoHdl     *apiinfo.Handler
	CatalogsHdl *apiinfo.CatalogsHandler

	// Linked players (Play Games / Game Center), read from Firebase Auth for the admin panel
	AccountHdl *account.Handler

	// Creates Firebase Auth email/password users (the admin panel's sign-in accounts)
	EmailUserCreator auth.EmailUserCreator

	// Email/password login and register, stored in Firestore (nil when Firestore or the session config is missing)
	UserHdl *user.Handler
	//FirebaseAuth    *auth.Client
	//StorageClient *storage.Client
	UsersHdl *account.UsersHandler // admin Users page; nil without Firestore
}

// NewFirebaseContainer returns (nil, nil) when Firebase is disabled; callers must nil-check the result
func NewFirebaseContainer(ctx context.Context, appCfg *config.AppConfig) (*FirebaseContainer, error) {
	if !appCfg.FirebaseEnabled() {
		return nil, nil
	}

	var err error
	fbApp, err := firebase.NewApp(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("Firebase init failed: %w", err)
	}

	container := &FirebaseContainer{
		FbApp: fbApp,
	}

	fbAuthClient, err := fbApp.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to init firebase auth: %w", err)
	}
	authProvider, err := auth.NewFirebaseAuthProvider(fbAuthClient)
	if err != nil {
		return nil, fmt.Errorf("failed to init firebase auth provider: %w", err)
	}
	container.FirebaseAuthMw = authProvider.Middleware()
	container.EmailUserCreator = auth.NewFirebaseEmailUserCreator(fbAuthClient)
	container.AccountHdl = account.NewHandler(account.NewService(account.FirebaseSource{Client: fbAuthClient}))

	// Firestore Database Service
	if appCfg.Firebase.UseFirestore {
		container.Firestore, err = fbApp.Firestore(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to init firebase firestore: %w", err)
		}
		container.UsersHdl = account.NewUsersHandler(account.NewUsers(
			user.NewFirestoreRepository(container.Firestore), account.FirebaseLookup{Client: fbAuthClient}))

		// Quest catalog is embedded at build time; an invalid one fails the boot
		catalog, err := quest.LoadCatalog()
		if err != nil {
			return nil, err
		}
		questRepo := quest.NewFirestoreRepository(container.Firestore, catalog.Version)
		container.QuestHdl = quest.NewHandler(quest.NewService(questRepo, catalog))
		container.SaveHdl = save.NewHandler(save.NewService(save.NewFirestoreRepository(container.Firestore)))
		// News: public items for everyone, dev items only for admin accounts (checked per request)
		container.NewsHdl = news.NewHandler(news.NewService(news.NewFirestoreRepository(container.Firestore)), auth.FirestoreAdminChecker(container.Firestore))
		// Item catalog (embedded, validated at boot like the quest table)
		items, err := item.LoadCatalog()
		if err != nil {
			return nil, err
		}
		container.RedeemHdl = redeem.NewHandler(redeem.NewService(redeem.NewFirestoreRepository(container.Firestore), items))
		// Gems (server-owned balance, spends, daily warp allowance) and store purchases that deliver them. The
		// Google Play verifier builds its credentials on the first purchase, so a missing Play API setup never
		// stops the boot.
		// Warps also need the store tutorial's third decoration in the player's quest progress (gem.WarpGate).
		gemOpts := []gem.Option{gem.WithWarpGate(gem.WarpGateFunc(quest.NewWarpGate(questRepo)))}
		// AdMob server-side verification: the callback route when ad units are set, the reward gate when required.
		if units := adssv.ParseAdUnits(appCfg.Ads.SSVAdUnits); len(units) > 0 {
			ssv := adssv.NewService(adssv.NewVerifier(units), adssv.NewFirestoreRepository(container.Firestore))
			container.AdSsvHdl = adssv.NewHandler(ssv)
			if appCfg.Ads.RequireSSV {
				gemOpts = append(gemOpts, gem.WithAdVerification(ssv))
			}
			log.Printf("[BOOT] AdMob SSV callback is ON (%d ad unit entries), ad rewards require it: %v", len(units), appCfg.Ads.RequireSSV)
		} else if appCfg.Ads.RequireSSV {
			log.Printf("[BOOT] ADS_REQUIRE_SSV is set but ADS_SSV_AD_UNITS is empty: ad rewards stay unverified")
		}
		container.GemHdl = gem.NewHandler(gem.NewService(gem.NewFirestoreRepository(container.Firestore), items, gemOpts...))
		// Gacha: the pool is embedded and validated at boot like the quest table; draws spend gems from the gem document.
		pool, err := gacha.LoadCatalog()
		if err != nil {
			return nil, err
		}
		// While the tutorial is on the character draw lessons the character row always holds one free draw (lessongate.go).
		lessonGate := gacha.WithLessonGate(gacha.LessonGateFunc(quest.NewDrawLessonGate(questRepo, catalog)))
		container.GachaHdl = gacha.NewHandler(gacha.NewService(gacha.NewFirestoreRepository(container.Firestore), pool, lessonGate))
		log.Printf("[BOOT] gacha pool version %d, %d pets, %d accessories", pool.Version, len(pool.Pets), len(pool.Accessories))
		playPackage := os.Getenv("PLAY_PACKAGE_NAME")
		if playPackage == "" {
			playPackage = "com.steadyshellshock.lettucemakemoney"
		}
		// The owned-pet list, rebuilt from the grants ledger (starter pets + Pet rewards).
		container.PetHdl = pet.NewHandler(pet.NewService(pet.NewFirestoreRepository(container.Firestore)))
		container.PetAdmin = pet.NewAdminHandler(pet.NewAdminService(pet.NewAdminRepository(container.Firestore)))
		// Pets' hearts (bond days) and the stories seen, in users/{uid}/private/bond.
		container.BondHdl = bond.NewHandler(bond.NewService(bond.NewFirestoreRepository(container.Firestore)), appCfg.Bond.Enabled)
		log.Printf("[BOOT] bond routes enabled: %v", appCfg.Bond.Enabled)
		container.IapHdl = iap.NewHandler(iap.NewService(iap.NewFirestoreRepository(container.Firestore), items, iap.NewGooglePlayVerifier(playPackage)))
		// Email players: stateless access tokens only (no Redis), users in Firestore
		if appCfg.SessionKeyUnsafe() {
			// config.yaml's key is public: tokens signed with it are forgeable, so there is no email login.
			log.Printf("[BOOT] email login is OFF: session.secret_key is the public development key; set SESSION_SECRET_KEY (local runs: app.allow_dev_session_key)")
		} else if appCfg.SessionJWT != nil {
			tokenMgr, err := session.NewTokenManager(appCfg.SessionJWT)
			if err != nil {
				return nil, fmt.Errorf("session token manager init failed: %w", err)
			}
			userSrv := user.NewService(user.NewFirestoreRepository(container.Firestore), session.NewService(tokenMgr, nil))
			container.UserHdl = user.NewHandler(userSrv)
		}

		container.InfoHdl = apiinfo.NewHandler(appCfg, map[string]apiinfo.Catalog{
			"quests": {Version: catalog.Version, Entries: len(catalog.Quests), Steps: questSteps(catalog)},
			"items":  {Version: items.Version, Entries: len(items.Items)},
			"gacha":  {Version: pool.Version, Entries: len(pool.Pets) + len(pool.Accessories)},
		})
		container.CatalogsHdl = apiinfo.NewCatalogsHandler(map[string]apiinfo.CatalogFile{
			"gacha":  {Path: "internal/gacha/data/pool.json", Version: pool.Version, Data: pool},
			"items":  {Path: "internal/item/data/items.json", Version: items.Version, Data: items},
			"quests": {Path: "internal/quest/data/quests.json", Version: catalog.Version}, // content: the Quests page
		})
		log.Printf("[BOOT] quest catalog version %d, %d quests", catalog.Version, len(catalog.Quests))
		log.Printf("[BOOT] item catalog version %d, %d items", items.Version, len(items.Items))
	}

	// Cloud Storage Service
	if appCfg.Firebase.UseStorage {
		fbStorageClient, err := fbApp.Storage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to init firebase storage: %w", err)
		}

		// 直接取得指定 Bucket 的 Handle（回傳型態即為 *storage.BucketHandle）
		container.StorageBucket, err = fbStorageClient.Bucket(appCfg.Firebase.StorageBucket)
		if err != nil {
			return nil, fmt.Errorf("failed to get bucket handle: %w", err)
		}

		// var storageClient *storage.Client
		// // 1. 取得 Firebase Storage Wrapper Client
		// fbStorageClient, err := fbApp.Storage(ctx)
		// if err != nil {
		// 	return nil, fmt.Errorf("failed to init firebase storage: %w", err)
		// }

		// // 2. 呼叫 .Client(ctx) 取得原生的 *storage.Client
		// storageClient, err = fbStorageClient.Client(ctx)
		// if err != nil {
		// 	return nil, fmt.Errorf("failed to get native gcs client: %w", err)
		// }

		// _ = storageClient // 成功取得 *storage.Client
	}

	// Firebase Cloud Messaging (FCM) Service
	if appCfg.Firebase.UseMessage {
		container.MessagingClient, err = fbApp.Messaging(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to init firebase messaging: %w", err)
		}
	}

	return container, nil
}

func (c *FirebaseContainer) Close() {
	if c == nil {
		return
	}

	if c.Firestore != nil {
		if err := c.Firestore.Close(); err != nil {
			log.Printf("failed to close firestore: %v", err)
		}
	}
}

// questSteps counts the steps of every quest in the catalog (shown on the admin info page next to the quest count).
func questSteps(c *quest.Catalog) int {
	n := 0
	for i := range c.Quests {
		n += len(c.Quests[i].Steps)
	}
	return n
}
