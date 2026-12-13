package quest

import (
	"strconv"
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

// The shipped catalog: the themed sets open in Chapter 4. tut_ch4_pool3 (the Sport team) starts after the chapter's
// first step and tut_ch4_pool4 (the Harbour crew) after its last watch (security_t2, second to last since catalog v43); each has one step (the card) whose reward opens its
// pool, so an account already past the step gets the set as well (the client starts the quest on its next boot).
func TestShippedThemedPoolQuests(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for i := range c.Quests {
		if c.Quests[i].ID == "sto_ch4_night_shift" {
			for _, st := range c.Quests[i].Steps {
				steps = append(steps, st.ID)
			}
		}
	}
	if len(steps) == 0 {
		t.Fatal("sto_ch4_night_shift is not in the catalog")
	}
	cases := []struct {
		id, after string
		pool      int
	}{
		{"tut_ch4_pool3", steps[0], 3},
		{"tut_ch4_pool4", steps[len(steps)-2], 4},
	}
	want := map[string]string{"tut_ch4_pool3": "page_four", "tut_ch4_pool4": "security_t2"}
	for _, tc := range cases {
		if tc.after != want[tc.id] {
			t.Errorf("Chapter 4's steps changed (%v): move %s's startAfter", steps, tc.id)
		}
		var def *Definition
		for i := range c.Quests {
			if c.Quests[i].ID == tc.id {
				def = &c.Quests[i]
			}
		}
		if def == nil {
			t.Errorf("%s is not in the catalog", tc.id)
			continue
		}
		if def.StartAfter == nil || def.StartAfter.Quest != "sto_ch4_night_shift" || def.StartAfter.Step != want[tc.id] {
			t.Errorf("%s: startAfter = %+v, want sto_ch4_night_shift / %s", tc.id, def.StartAfter, want[tc.id])
		}
		if len(def.Steps) != 1 || !def.Steps[0].NeedsGrants() {
			t.Errorf("%s: steps = %+v", tc.id, def.Steps)
			continue
		}
		r := def.Steps[0].Rewards
		if len(r) != 1 || r[0].Type != RewardUnlock || r[0].Key != grant.GachaPoolPrefix+strconv.Itoa(tc.pool) {
			t.Errorf("%s: rewards = %+v", tc.id, r)
		}
	}
}
