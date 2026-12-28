package handler

import (
	"context"
	"encoding/json"
	"errors"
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
	Shutdown        context.CancelFunc
	Done            <-chan struct{}
}

func NewHandler(ctx context.Context, adapter platform.Adapter, botCache cache.Cache, botPubSub pubsub.Pubsub) (*Handler, error) {
	commandSettings, err := settings.NewSettings(adapter.SettingsURL())
	if err != nil {
		return nil, fmt.Errorf("load command settings: %w", err)
	}
	users.SetupUsers(adapter, botCache)

	rb, ok, err := botCache.Get("sys_restarted_by_user")
	if err != nil {
		return nil, fmt.Errorf("read restart marker: %w", err)
	}
	if ok {
		var encoded []byte
		switch value := rb.(type) {
		case []byte:
			encoded = value
		case string:
			encoded = []byte(value)
		default:
			return nil, errors.New("restart marker has an unexpected cache type")
		}
		var rm map[string]string
		if err := json.Unmarshal(encoded, &rm); err != nil {
			return nil, fmt.Errorf("decode restart marker: %w", err)
		}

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

	h.Done = mRH.StartMessageHandler(ctx)

	return h, err
}

func (h *Handler) HandleMessage(ctx context.Context, message platform.Message) error {
	if message.IsBot {
		return nil
	}
	if err := users.HandleMessage(message, h.Cache); err != nil {
		return err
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
		return nil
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
