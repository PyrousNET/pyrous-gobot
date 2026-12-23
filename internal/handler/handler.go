package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/comms"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
	"github.com/pyrousnet/pyrous-gobot/internal/pubsub"
	"github.com/pyrousnet/pyrous-gobot/internal/settings"
	"github.com/pyrousnet/pyrous-gobot/internal/users"
)

type Handler struct {
	Cache           cache.Cache
	Pubsub          pubsub.Pubsub
	Settings        *settings.Settings
	Adapter         platform.Adapter
	ResponseChannel chan comms.Response
	Quit            chan bool
}

func NewHandler(adapter platform.Adapter, botCache cache.Cache, botPubSub pubsub.Pubsub) (*Handler, error) {
	commandSettings, err := settings.NewSettings(adapter.SettingsURL())
	users.SetupUsers(adapter, botCache)

	rb, ok, err := botCache.Get("sys_restarted_by_user")
	if ok {
		var rm map[string]string
		json.Unmarshal([]byte(rb.(string)), &rm)

		if err := adapter.Send(context.Background(), platform.Response{ReplyChannelId: rm["channel"], Message: "I'm back, baby!", Type: "post"}); err != nil {
			log.Print(err)
		}
		if err := adapter.Send(context.Background(), platform.Response{UserId: rm["user"], Message: "See?  😉", Type: "dm"}); err != nil {
			log.Print(err)
		}

		botCache.Clean("sys_restarted_by_user")
	}
	mRH := comms.MessageHandler{
		Adapter:    adapter,
		ResponseCh: make(chan comms.Response, 50),
		Cache:      botCache,
	}

	h := &Handler{
		Settings:        commandSettings,
		Adapter:         adapter,
		Cache:           botCache,
		Pubsub:          botPubSub,
		ResponseChannel: mRH.ResponseCh,
	}

	mRH.StartMessageHandler()

	return h, err
}

func (h *Handler) HandleMessage(ctx context.Context, message platform.Message) error {
	if message.IsBot {
		return nil
	}
	if message.Channel.ID == h.Adapter.DebugChannel().ID {
		return h.HandleMsgFromDebuggingChannel(ctx, message)
	}

	commandTrigger := h.Settings.GetCommandTrigger()
	gameTrigger := h.Settings.GetGameTrigger()
	triggerType := ""
	if commandTrigger != "" && strings.HasPrefix(message.Text, commandTrigger) {
		triggerType = "command"
	} else if gameTrigger != "" && strings.HasPrefix(message.Text, gameTrigger) {
		triggerType = "game"
	}
	if triggerType == "" {
		if strings.HasPrefix(message.Text, "!") || strings.HasPrefix(message.Text, "$") {
			return h.SendErrorResponse(ctx, message, fmt.Sprintf("Command ignored: configured triggers are command_start=%q game_start=%q.", commandTrigger, gameTrigger))
		}
	}
	return h.HandleMsgFromChannel(ctx, triggerType, message)
}

func (h *Handler) HandleMsgFromChannel(ctx context.Context, triggerType string, message platform.Message) error {
	switch triggerType {
	case "command":
		return h.HandleCommand(ctx, message)
	case "game":
		return h.HandleGame(ctx, message)
	default:
		return users.HandleMessage(message, h.Cache)
	}
}

func (h *Handler) HandleMsgFromDebuggingChannel(ctx context.Context, message platform.Message) error {
	// Lets only reponded to messaged posted events
	println("responding to debugging channel msg")
	for _, word := range []string{"alive", "up", "running", "hello"} {
		if matched, _ := regexp.MatchString(`(?:^|\W)`+word+`(?:$|\W)`, message.Text); matched {
			return h.Adapter.Send(ctx, platform.Response{ReplyChannelId: message.Channel.ID, ReplyToID: message.ID, Message: "Yes I'm running", Type: "post"})
		}
	}
	return h.Adapter.Send(ctx, platform.Response{ReplyChannelId: message.Channel.ID, ReplyToID: message.ID, Message: "I did not understand you!", Type: "post"})
}

func (h *Handler) SendErrorResponse(ctx context.Context, message platform.Message, text string) error {
	return h.Adapter.Send(ctx, platform.Response{UserId: message.User.ID, Message: text, Type: "dm"})
}
