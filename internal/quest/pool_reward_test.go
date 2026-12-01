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
