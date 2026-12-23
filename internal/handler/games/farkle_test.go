package games

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/comms"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
	"github.com/pyrousnet/pyrous-gobot/internal/users"
)

func TestFarkleEndToEndFinalRound(t *testing.T) {
	c := cache.GetLocalCache()
	addTestUser(t, c, "alice")
	addTestUser(t, c, "bob")

	channel := &platform.Channel{ID: "chan1", Name: "chan1"}
	responses := make(chan comms.Response, 20)
	play := func(sender, body string) {
		t.Helper()
		err := BotGame{}.Farkle(BotGame{
			body:            body,
			sender:          sender,
			ReplyChannel:    channel,
			ResponseChannel: responses,
			Cache:           c,
		})
		if err != nil {
			t.Fatalf("call from %s failed: %v", sender, err)
		}
	}

	// Join lobby
	play("alice", "")
	play("bob", "")
	play("alice", "start")

	// Lower the goal to finish quickly.
	game, ok, err := loadFarkle(channel.ID, c)
	if err != nil || !ok {
		t.Fatalf("expected game in cache: %v", err)
	}
	game.TargetScore = 500
	saveFarkle(game, c)

	// Deterministic rolls.
	originalRoll := rollDiceFn
	defer func() { rollDiceFn = originalRoll }()
	rollDiceFn = (&testRoller{rolls: [][]int{
		{1, 1, 1, 1, 1, 1}, // Alice
		{2, 3, 4, 6, 2, 3}, // Bob (farkle, ends final round)
	}}).roll

	play("alice", "roll")
	play("alice", "keep 1 1 1 1 1 1")
	play("alice", "bank") // triggers final round

	play("bob", "roll") // farkle in final round ends game

	// Collect final response
	close(responses)
	var lastMsg string
	for r := range responses {
		lastMsg = r.Message
	}

	if !strings.Contains(lastMsg, "Winner: alice") {
		t.Fatalf("expected final winner message for alice, got: %s", lastMsg)
	}

	// Game state should be cleared.
	_, ok, _ = c.Get(farklePrefix + channel.ID)
	if ok {
		t.Fatalf("expected farkle game to be cleared after completion")
	}
}

func TestFarkleTracksPointsWhenUserIdMissing(t *testing.T) {
	c := cache.GetLocalCache()
	addTestUserNoID(t, c, "alice")
	addTestUserNoID(t, c, "bob")

	channel := &platform.Channel{ID: "chan2", Name: "chan2"}
	responses := make(chan comms.Response, 10)

	originalRoll := rollDiceFn
	defer func() { rollDiceFn = originalRoll }()
	rollDiceFn = (&testRoller{rolls: [][]int{
		{1, 3, 2, 6, 1, 2}, // alice
	}}).roll

	play := func(sender, body string) {
		t.Helper()
		err := BotGame{}.Farkle(BotGame{
			body:            body,
			sender:          sender,
			ReplyChannel:    channel,
			ResponseChannel: responses,
			Cache:           c,
		})
		if err != nil {
			t.Fatalf("call from %s failed: %v", sender, err)
		}
	}

	play("alice", "")
	play("bob", "")
	play("alice", "start")
	play("alice", "roll")
	play("alice", "keep 2 dice")
	play("alice", "bank")

	game, ok, err := loadFarkle(channel.ID, c)
	if err != nil || !ok {
		t.Fatalf("expected farkle game loaded: %v", err)
	}

	aliceKey := playerKey(users.User{Name: "alice"})
	if game.Scores[aliceKey] <= 0 {
		t.Fatalf("expected alice to have points recorded, got %d", game.Scores[aliceKey])
	}
}

func TestFinalRoundSummaryUsesPlayerKey(t *testing.T) {
	c := cache.GetLocalCache()
	addTestUserNoID(t, c, "alice")
	addTestUserNoID(t, c, "bob")

	channel := &platform.Channel{ID: "chan3", Name: "chan3"}
	responses := make(chan comms.Response, 20)

	originalRoll := rollDiceFn
	defer func() { rollDiceFn = originalRoll }()
	rollDiceFn = (&testRoller{rolls: [][]int{
		{1, 1, 1, 1, 1, 1}, // alice hits target
		{2, 3, 4, 6, 2, 3}, // bob farkles in final round
	}}).roll

	play := func(sender, body string) {
		t.Helper()
		err := BotGame{}.Farkle(BotGame{
			body:            body,
			sender:          sender,
			ReplyChannel:    channel,
			ResponseChannel: responses,
			Cache:           c,
		})
		if err != nil {
			t.Fatalf("call from %s failed: %v", sender, err)
		}
	}

	play("alice", "")
	play("bob", "")
	play("alice", "start")

	// Lower goal for test brevity.
	game, ok, err := loadFarkle(channel.ID, c)
	if err != nil || !ok {
		t.Fatalf("expected game: %v", err)
	}
	game.TargetScore = 500
	saveFarkle(game, c)

	play("alice", "roll")
	play("alice", "keep 6 dice")
	play("alice", "bank") // triggers final round
	play("bob", "roll")   // farkles, should end game

	close(responses)
	found := false
	for r := range responses {
		if strings.Contains(r.Message, "Game over! Winner: alice") {
			found = true
			if !(strings.Contains(r.Message, "| alice") || strings.Contains(r.Message, "**alice")) {
				t.Fatalf("expected final scores to include alice entry, got: %s", r.Message)
			}
		}
	}
	if !found {
		t.Fatalf("expected final round summary message")
	}
}

func TestBotAutoTurnPlaysAndReturnsToHuman(t *testing.T) {
	c := cache.GetLocalCache()
	addTestUser(t, c, "alice")

	channel := &platform.Channel{ID: "chan4", Name: "chan4"}
	responses := make(chan comms.Response, 20)

	originalRoll := rollDiceFn
	defer func() { rollDiceFn = originalRoll }()
	rollDiceFn = (&testRoller{rolls: [][]int{
		{1, 1, 1, 5, 2, 3}, // bot scoring roll
	}}).roll

	play := func(body string) {
		err := BotGame{}.Farkle(BotGame{
			body:            body,
			sender:          "alice",
			ReplyChannel:    channel,
			ResponseChannel: responses,
			Cache:           c,
		})
		if err != nil {
			t.Fatalf("call failed: %v", err)
		}
	}

	play("")         // create lobby
	play("addbot 1") // add bot
	play("start")    // start game
	play("bank")     // human banks zero, bot should auto-play

	game, ok, err := loadFarkle(channel.ID, c)
	if err != nil || !ok {
		t.Fatalf("expected farkle game loaded: %v", err)
	}

	// After bot turn, it should have points and turn should return to human.
	if game.Scores["Computer 1"] <= 0 {
		t.Fatalf("expected bot to have scored, got %d", game.Scores["Computer 1"])
	}
	if game.CurrentTurn != 0 {
		t.Fatalf("expected turn to return to human (index 0), got %d", game.CurrentTurn)
	}
}

func TestFarkleScoreCommandShowsTable(t *testing.T) {
	c := cache.GetLocalCache()
	addTestUser(t, c, "alice")
	addTestUser(t, c, "bob")

	channel := &platform.Channel{ID: "chan-score", Name: "chan-score"}
	responses := make(chan comms.Response, 10)
	play := func(sender, body string) {
		t.Helper()
		err := BotGame{}.Farkle(BotGame{
			body:            body,
			sender:          sender,
			ReplyChannel:    channel,
			ResponseChannel: responses,
			Cache:           c,
		})
		if err != nil {
			t.Fatalf("call from %s failed: %v", sender, err)
		}
	}

	play("alice", "")
	play("bob", "")
	play("alice", "start")

	// Give alice a score so ordering is obvious.
	game, ok, err := loadFarkle(channel.ID, c)
	if err != nil || !ok {
		t.Fatalf("expected farkle game loaded: %v", err)
	}
	game.Scores[playerKey(users.User{Id: "alice", Name: "alice"})] = 750
	saveFarkle(game, c)

	play("alice", "score")

	close(responses)
	var scoreMsg string
	for r := range responses {
		if strings.Contains(r.Message, "Scores:") {
			scoreMsg = r.Message
		}
	}

	if scoreMsg == "" {
		t.Fatalf("expected a score message")
	}
	if !strings.Contains(scoreMsg, "| Player | Score |") {
		t.Fatalf("expected markdown table headers, got: %s", scoreMsg)
	}
	if !strings.Contains(scoreMsg, "**alice (turn)**") && !strings.Contains(scoreMsg, "alice") {
		t.Fatalf("expected alice to appear in score table, got: %s", scoreMsg)
	}
}

type testRoller struct {
	rolls [][]int
	idx   int
}

func (tr *testRoller) roll(n int) []int {
	if tr.idx >= len(tr.rolls) {
		return rollDice(n)
	}
	roll := tr.rolls[tr.idx]
	tr.idx++
	return roll[:n]
}

func addTestUser(t *testing.T, c cache.Cache, name string) {
	t.Helper()
	u := users.User{Id: name, Name: name}
	data, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}
	c.Put(users.KeyPrefix+name, data)
}

func addTestUserNoID(t *testing.T, c cache.Cache, name string) {
	t.Helper()
	u := users.User{Name: name}
	data, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}
	c.Put(users.KeyPrefix+name, data)
}
