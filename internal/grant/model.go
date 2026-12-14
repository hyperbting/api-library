// Package grant is the per-user ledger of rewards the server hands out (redeem codes now; IAP receipts and
// support gifts later). A grant is created once, is idempotent by ID, and is delivered to the client, which
// applies it and reports it back as claimed together with its next save snapshot (see package save).
package grant

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

// Firestore layout (server-only; security rules deny all client access to users/{uid}/private/*):
//
//	users/{uid}/private/grants   Doc, one document per user
const (
	UsersCollection   = "users"
	PrivateCollection = "private"
	GrantsDocID       = "grants"

	SchemaVersion = 1

	// Upper bound on stored grants per user, so the document stays small. A claimed grant is kept
	// (its ID is what makes a redeem or a receipt idempotent).
	MaxGrants = 500

	MaxRewardsPerGrant = 10

	// Redeem throttle: failed attempts allowed per window, counted on the user's grants document
	// (Cloud Run has no Redis, and instances do not share memory).
	RedeemMaxFailures = 10
	RedeemWindow      = time.Hour
)

type RewardType string

// Values match the quest reward names in the Unity client (QuestRewardType) where they overlap.
const (
	RewardCash   RewardType = "Cash"
	RewardPull   RewardType = "Pull"
	RewardUnlock RewardType = "Unlock"
	// RewardTimeWarp: Amount is hours of the player's current income. The server cannot know the income
	// (the economy runs on the client), so the client computes the cash when it applies the grant.
	RewardTimeWarp RewardType = "TimeWarp"
	// RewardGem: premium currency. Amount is a whole number of gems. Unlike the other types the balance is
	// server-owned (package gem): the gems of a grant are credited when the gem service next reads the user's
	// state, and the client only shows the balance the server reports. Claiming the grant changes nothing.
	RewardGem RewardType = "Gem"
	// RewardPet: the player now owns a pet. Key is the pet's Addressable address in the Unity client (one of
	// KnownPets), Amount is unused. Ownership is the set of Pet rewards in the ledger, claimed or not (package pet),
	// so the list can always be rebuilt from the server; the client applies the grant to its own owned list.
	RewardPet RewardType = "Pet"

	// MaxGemsPerReward bounds one Gem reward line (a pack plus its bonus is a few thousand).
	MaxGemsPerReward = 1_000_000
)

type Source string

const (
	SourceRedeem Source = "redeem"
	SourceIAP    Source = "iap"
	SourceAdmin  Source = "admin"
	// SourceGems: bought with gems (a time warp), see package gem. ID "gem:<requestId>".
	SourceGems Source = "gems"
	// SourceQuest: the Gem reward of a quest step (package quest). ID "quest:<questId>:<stepId>".
	SourceQuest Source = "quest"
	// SourceAds: a rewarded ad (a warp), see package gem. ID "ad:<requestId>".
	SourceAds Source = "ads"
	// SourceGacha: the new pets and the duplicate cash of a gacha draw (package gacha). IDs "gacha:<requestId>:pets"
	// and "gacha:<requestId>:cash".
	SourceGacha Source = "gacha"
)

var (
	ErrInvalidReward = errors.New("invalid reward")
	ErrTooManyGrants = errors.New("too many grants")
)

// GachaPoolPrefix starts the Unlock key that opens a gacha pool ("gacha_pool_2"); package gacha reads it from the ledger.
const GachaPoolPrefix = "gacha_pool_"

// StarterPets are owned by every account without a grant.
var StarterPets = []string{"Pet_Tortoise"}

// KnownPets are the pets a Pet reward may name: the Addressable addresses of the Unity client's Characters group.
// One entry per pet: art variants (Pet_DobermanSide, Pet_Tortoise128) are not pets of their own.
var KnownPets = map[string]bool{
	"Pet_Tortoise": true,
	"Pet_Turtle":   true,
	"Pet_Wani":     true,
	"Pet_Squirrel": true,
	"Pet_Raccoon":  true,
	// Gacha pool pets (internal/gacha/data/pool.json) and the rest of CustomerManager.StaffChoices.
	"Pet_Cheetah":    true,
	"Pet_Sloth":      true,
	"Pet_Doberman":   true,
	"Pet_Corgi":      true,
	"Pet_Hamster":    true,
	"Pet_Owl":        true,
	"Pet_Shepherd":   true,
	"Pet_Hare":       true, // the Finale's story pet (hare_asks, catalog v44): a quest reward, never drawn
	"Pet_Ragdoll":    true,
	"Pet_Exotic":     true, // the kimono cat: a Chapter 3 story pet since catalog v36 (kimono_inspection), no longer drawn
	"Pet_ExoticBlue": true, // the gacha Exotic Shorthair (pool 2 since pool v11): bare, blue-grey, so it can wear accessories
	"Pet_Sheep":      true,
	"Pet_Duck":       true,
	"Pet_Beaver":     true,
	"Pet_Crow":       true,
	"Pet_Pig":        true,
	"Pet_Woodpecker": true,
	"Pet_Capybara":   true,
	// Story pets (granted by a quest step, not drawn): the Parrot joins in Chapter 2 (parrot_joins), the Advertiser.
	"Pet_Parrot": true,
	// Chapter 3 story pets (quest rewards only, never in the gacha pool): Dip, Pebble and Fuse.
	"Pet_Otter":   true,
	"Pet_Penguin": true,
	"Pet_Mouse":   true,
	// Chapter 4 story pet (young_raccoon): the Dog's apprentice, Security.
	"Pet_YoungRaccoon": true,
	// The Sport team gacha set (pool 3 since pool v14, opened by tut_ch4_pool3 at the start of Chapter 4).
	"Pet_Kangaroo": true,
	"Pet_Bear":     true,
	"Pet_Giraffe":  true,
	"Pet_RedPanda": true,
	// The Harbour crew gacha set (pool 4 since pool v15, opened by tut_ch4_pool4 at the end of Chapter 4).
	"Pet_Crab":    true,
	"Pet_Walrus":  true,
	"Pet_Seal":    true,
	"Pet_Octopus": true,
	// The Hometown crew additions (pool 1 since pool v16, 2026-12-05; the Koala nurse too).
	"Pet_Hedgehog": true,
	"Pet_Chick":    true,
	"Pet_Frog":     true,
	// The civic crew additions (pool 2 since pool v16, 2026-12-05).
	"Pet_Dalmatian": true,
	"Pet_Pelican":   true,
	"Pet_Koala":     true,
	// Pool v18 (2026-12-05): the themed sets' fifth pets and pool 1's second Security (placeholder art until drawn).
	"Pet_Meerkat": true,
	"Pet_Puffin":  true,
	"Pet_Goose":   true,
}

// Reward mirrors DTO.Quest.GrantedReward in the Unity client ({type, key, amount, itemId, count}).
// Amount is the total: the item's unit amount times Count. ItemID and Count are for display only (the
// client applies Type, Key and Amount), and are empty for rewards that did not come from an item.
type Reward struct {
	Type   RewardType `firestore:"type" json:"type"`
	Key    string     `firestore:"key" json:"key"`
	Amount float64    `firestore:"amount" json:"amount"`
	ItemID string     `firestore:"itemId,omitempty" json:"itemId,omitempty"`
	Count  int        `firestore:"count,omitempty" json:"count,omitempty"`
}

func (r Reward) Validate() error {
	if math.IsNaN(r.Amount) || math.IsInf(r.Amount, 0) || r.Amount < 0 {
		return fmt.Errorf("%w: amount %v", ErrInvalidReward, r.Amount)
	}
	if len(r.Key) > 64 {
		return fmt.Errorf("%w: key too long", ErrInvalidReward)
	}
	switch r.Type {
	case RewardCash, RewardPull:
		if r.Amount <= 0 {
			return fmt.Errorf("%w: %s needs an amount", ErrInvalidReward, r.Type)
		}
	case RewardTimeWarp:
		if r.Amount <= 0 || r.Amount > 24*7 {
			return fmt.Errorf("%w: TimeWarp hours must be in (0, 168]", ErrInvalidReward)
		}
	case RewardGem:
		if r.Amount < 1 || r.Amount > MaxGemsPerReward || r.Amount != math.Trunc(r.Amount) {
			return fmt.Errorf("%w: Gem amount must be a whole number in [1, %d]", ErrInvalidReward, MaxGemsPerReward)
		}
	case RewardUnlock:
		if r.Key == "" {
			return fmt.Errorf("%w: Unlock needs a key", ErrInvalidReward)
		}
	case RewardPet:
		if !KnownPets[r.Key] {
			return fmt.Errorf("%w: unknown pet %q", ErrInvalidReward, r.Key)
		}
	default:
		return fmt.Errorf("%w: unknown type %q", ErrInvalidReward, r.Type)
	}
	return nil
}

// ValidateRewards checks a reward list as it would be stored in a grant or a code.
func ValidateRewards(rewards []Reward) error {
	if len(rewards) == 0 || len(rewards) > MaxRewardsPerGrant {
		return fmt.Errorf("%w: need 1..%d rewards", ErrInvalidReward, MaxRewardsPerGrant)
	}
	for _, r := range rewards {
		if err := r.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Grant is one delivery of rewards. ID is deterministic per source ("redeem:<CODE>", later "iap:<txn>"),
// which is what makes creating it twice a no-op.
type Grant struct {
	ID        string    `firestore:"id" json:"id"`
	Source    Source    `firestore:"source" json:"source"`
	SourceRef string    `firestore:"sourceRef" json:"sourceRef"`
	Rewards   []Reward  `firestore:"rewards" json:"rewards"`
	CreatedAt time.Time `firestore:"createdAt" json:"createdAt"`
	// Set when the client reported the grant as applied; nil while it is still waiting.
	ClaimedAt *time.Time `firestore:"claimedAt,omitempty" json:"-"`
}

// Doc is stored at users/{uid}/private/grants.
type Doc struct {
	SchemaVersion int               `firestore:"schemaVersion"`
	Grants        map[string]*Grant `firestore:"grants"`
	UpdatedAt     time.Time         `firestore:"updatedAt"`

	// Redeem throttle: failed attempts since RedeemWindowStart.
	RedeemFailures    int       `firestore:"redeemFailures"`
	RedeemWindowStart time.Time `firestore:"redeemWindowStart"`

	// PetLog records every admin change to the player's pets (package pet), oldest first, the last MaxPetLog kept.
	// Every package writes this document whole, so the log must be a field here to survive their writes.
	PetLog []PetLogEntry `firestore:"petLog,omitempty"`
}

// PetAction is what one PetLog entry did.
type PetAction string

const (
	PetAdd    PetAction = "add"
	PetRemove PetAction = "remove"
	PetReset  PetAction = "reset"

	// MaxPetLog bounds the log, so the document stays small (an entry of a reset archives a few dozen grants).
	MaxPetLog = 50
)

// PetLogEntry is one admin change to a player's pets (panel page "Pets", or the Dev tab on the admin's own account).
// An add names the grants it created; a remove or a reset archives what it took out of the ledger: a grant that gave
// only pets is moved here whole (its ID is free again, so a replayed quest or tutorial can grant the pet anew), a
// grant with other rewards too keeps them and only its pet lines are copied here.
type PetLogEntry struct {
	RequestID string    `firestore:"requestId" json:"requestId"`
	Action    PetAction `firestore:"action" json:"action"`
	Pets      []string  `firestore:"pets" json:"pets"`
	By        string    `firestore:"by" json:"by"`
	Note      string    `firestore:"note,omitempty" json:"note,omitempty"`
	At        time.Time `firestore:"at" json:"at"`
	GrantIDs  []string  `firestore:"grantIds,omitempty" json:"grantIds,omitempty"`
	Archived  []Grant   `firestore:"archived,omitempty" json:"archived,omitempty"`
}

// AppendPetLog adds e and drops the oldest entries past MaxPetLog.
func (d *Doc) AppendPetLog(e PetLogEntry) {
	d.PetLog = append(d.PetLog, e)
	if over := len(d.PetLog) - MaxPetLog; over > 0 {
		d.PetLog = append([]PetLogEntry(nil), d.PetLog[over:]...)
	}
}

// PetLogEntryFor returns the entry written for requestID, or nil: an admin change is done once per request.
func (d *Doc) PetLogEntryFor(requestID string) *PetLogEntry {
	for i := range d.PetLog {
		if d.PetLog[i].RequestID == requestID {
			return &d.PetLog[i]
		}
	}
	return nil
}

// LastPetRemoval is the time of the newest remove or reset (zero if none). A client whose owned list predates it
// replaces that list with the server's, which is how a removal reaches a device that only ever adds pets.
func (d *Doc) LastPetRemoval() time.Time {
	var t time.Time
	for _, e := range d.PetLog {
		if (e.Action == PetRemove || e.Action == PetReset) && e.At.After(t) {
			t = e.At
		}
	}
	return t
}

func NewDoc() *Doc {
	return &Doc{SchemaVersion: SchemaVersion, Grants: map[string]*Grant{}}
}

func (d *Doc) Has(id string) bool {
	_, ok := d.Grants[id]
	return ok
}

// Add stores g unless a grant with the same ID exists (then it returns false and changes nothing).
func (d *Doc) Add(g Grant) (bool, error) {
	if d.Grants == nil {
		d.Grants = map[string]*Grant{}
	}
	if d.Has(g.ID) {
		return false, nil
	}
	if len(d.Grants) >= MaxGrants {
		return false, ErrTooManyGrants
	}
	c := g
	c.Rewards = append([]Reward(nil), g.Rewards...)
	d.Grants[g.ID] = &c
	return true, nil
}

// Claim marks the named grants as applied; unknown or already claimed IDs are ignored. It reports how many changed.
func (d *Doc) Claim(ids []string, now time.Time) int {
	n := 0
	for _, id := range ids {
		if g := d.Grants[id]; g != nil && g.ClaimedAt == nil {
			t := now
			g.ClaimedAt = &t
			n++
		}
	}
	return n
}

// Unclaimed returns the grants still waiting for the client, oldest first.
func (d *Doc) Unclaimed() []Grant {
	out := []Grant{}
	for _, g := range d.Grants {
		if g.ClaimedAt == nil {
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// RedeemLocked reports whether the user used up the failed attempts of the current window.
func (d *Doc) RedeemLocked(now time.Time) bool {
	if now.Sub(d.RedeemWindowStart) >= RedeemWindow {
		return false
	}
	return d.RedeemFailures >= RedeemMaxFailures
}

// NoteRedeemFailure counts a failed attempt, starting a new window when the last one has passed.
func (d *Doc) NoteRedeemFailure(now time.Time) {
	if now.Sub(d.RedeemWindowStart) >= RedeemWindow {
		d.RedeemWindowStart = now
		d.RedeemFailures = 0
	}
	d.RedeemFailures++
}
