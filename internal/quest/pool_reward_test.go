package quest

import (
	"testing"

	"api-library/internal/grant"
)

// tut_g: one step that opens pool 2, one with an ordinary unlock.
const poolCatalog = `{
  "version": 1,
  "quests": [
    {"id": "tut_g", "type": "Tutorial", "initial": true, "steps": [
      {"id": "decor", "condition": {"eventType": "StateChanged", "key": "store.x.decor.count", "target": 3},
       "rewards": [{"type": "Unlock", "key": "gacha_pool_2", "amount": 1}]},
      {"id": "plain", "condition": {"eventType": "ActionDone", "key": "k", "target": 1},
       "rewards": [{"type": "Unlock", "key": "home.x", "amount": 1}]}
    ]}
  ]
}`

// The gacha reads open pools from the ledger, so a pool unlock must be stored there, once, and still reach the client.
func TestPoolUnlockIsStoredAsAGrantAndSentToTheClient(t *testing.T) {
	c, err := ParseCatalog([]byte(poolCatalog))
	if err != nil {
		t.Fatal(err)
	}
	repo := newMemRepo()
	s := NewService(repo, c)

	res := complete(t, s, "tut_g", "decor", 0)
	if !res.Accepted || len(res.Granted) != 1 || res.Granted[0].Key != "gacha_pool_2" {
		t.Fatalf("response = %+v", res)
	}
	d := repo.grants["uid"]
	if d == nil {
		t.Fatal("no grants document")
	}
	g := d.Grants["quest:tut_g:decor:unlock:gacha_pool_2"]
	if g == nil || g.ClaimedAt == nil || len(g.Rewards) != 1 || g.Rewards[0].Type != grant.RewardUnlock || g.Rewards[0].Key != "gacha_pool_2" {
		t.Fatalf("grant = %+v", g)
	}

	// Replayed after a quest reset: accepted, nothing is added.
	delete(repo.docs, "uid")
	if res := complete(t, s, "tut_g", "decor", 0); !res.Accepted {
		t.Fatalf("replay = %+v", res)
	}
	// An ordinary unlock is the client's alone.
	complete(t, s, "tut_g", "plain", 1)
	if n := len(repo.grants["uid"].Grants); n != 1 {
		t.Errorf("grants = %d, want 1", n)
	}
}

// The shipped catalog: tut_ch4_pool3 starts after Chapter 4's last step and its one step (the card) opens pool 3, so an
// account that already finished Chapter 4 gets the Sport team as well (the client starts the quest on its next boot).
func TestShippedPoolThreeQuest(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var def *Definition
	for i := range c.Quests {
		if c.Quests[i].ID == "tut_ch4_pool3" {
			def = &c.Quests[i]
		}
	}
	if def == nil {
		t.Fatal("tut_ch4_pool3 is not in the catalog")
	}
	if def.StartAfter == nil || def.StartAfter.Quest != "sto_ch4_night_shift" || def.StartAfter.Step != "security_t2" {
		t.Fatalf("startAfter = %+v", def.StartAfter)
	}
	ch4 := c.Quests
	last := ""
	for i := range ch4 {
		if ch4[i].ID == "sto_ch4_night_shift" {
			last = ch4[i].Steps[len(ch4[i].Steps)-1].ID
		}
	}
	if last != "security_t2" {
		t.Errorf("Chapter 4 now ends at %q: move tut_ch4_pool3's startAfter", last)
	}
	if len(def.Steps) != 1 || !def.Steps[0].NeedsGrants() {
		t.Fatalf("steps = %+v", def.Steps)
	}
	r := def.Steps[0].Rewards
	if len(r) != 1 || r[0].Type != RewardUnlock || r[0].Key != grant.GachaPoolPrefix+"3" {
		t.Errorf("rewards = %+v", r)
	}
}
