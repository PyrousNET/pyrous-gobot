// Package discord adapts Discord Gateway events and REST calls to the bot's
// platform contract.
package discord

import (
	"context"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

const adapterID = "discord"

const discordMessageLimit = 1900

type Adapter struct {
	session        *discordgo.Session
	settingsURL    string
	debugChannelID string
}

func New(token, settingsURL, debugChannelID string) (*Adapter, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("create Discord adapter: bot token is empty")
	}
	auth := token
	if !strings.HasPrefix(auth, "Bot ") {
		auth = "Bot " + auth
	}
	session, err := discordgo.New(auth)
	if err != nil {
		return nil, fmt.Errorf("create Discord session: %w", err)
	}
	session.Identify.Intents = discordgo.IntentsGuilds |
		discordgo.IntentGuildMessages |
		discordgo.IntentDirectMessages |
		discordgo.IntentMessageContent

	return &Adapter{
		session:        session,
		settingsURL:    settingsURL,
		debugChannelID: strings.TrimSpace(debugChannelID),
	}, nil
}

func (a *Adapter) ID() string { return adapterID }

func (a *Adapter) Run(ctx context.Context, handler platform.Handler) error {
	a.session.AddHandler(func(_ *discordgo.Session, ready *discordgo.Ready) {
		log.Printf("Discord connected as %s", ready.User.Username)
	})
	a.session.AddHandler(func(_ *discordgo.Session, event *discordgo.MessageCreate) {
		message, ok := a.messageFromEvent(event)
		if !ok {
			return
		}
		if err := handler(ctx, message); err != nil && ctx.Err() == nil {
			log.Printf("Discord message handler: %v", err)
		}
	})

	if err := a.session.Open(); err != nil {
		return fmt.Errorf("open Discord Gateway: %w", err)
	}
	<-ctx.Done()
	if err := a.session.Close(); err != nil {
		return fmt.Errorf("close Discord Gateway: %w", err)
	}
	return nil
}

func (a *Adapter) Send(ctx context.Context, response platform.Response) error {
	switch response.Type {
	case "post":
		return a.sendMessage(ctx, response.ReplyChannelId, response.Message, response.ReplyToID)
	case "command":
		return a.sendMessage(ctx, response.ReplyChannelId, commandText(response.Message), "")
	case "dm":
		return a.sendDirectMessage(ctx, response.UserId, response.Message)
	case "shutdown":
		if err := a.sendDirectMessage(ctx, response.UserId, response.Message); err != nil {
			return err
		}
		return a.sendMessage(ctx, response.ReplyChannelId, "Awe, Crap!", "")
	default:
		return fmt.Errorf("unsupported Discord response type %q", response.Type)
	}
}

func (a *Adapter) sendDirectMessage(ctx context.Context, userID, message string) error {
	if userID == "" {
		return fmt.Errorf("send Discord direct message: user ID is empty")
	}
	channel, err := a.session.UserChannelCreate(userID, discordgo.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("open Discord direct message: %w", err)
	}
	return a.sendMessage(ctx, channel.ID, message, "")
}

func (a *Adapter) sendMessage(ctx context.Context, channelID, message, replyToID string) error {
	if channelID == "" {
		return fmt.Errorf("send Discord message: channel ID is empty")
	}
	chunks := splitMessage(message, discordMessageLimit)
	for i, chunk := range chunks {
		reference := (*discordgo.MessageReference)(nil)
		if i == 0 && replyToID != "" {
			reference = &discordgo.MessageReference{ChannelID: channelID, MessageID: replyToID}
		}
		_, err := a.session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Content:         chunk,
			Reference:       reference,
			AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
		}, discordgo.WithContext(ctx))
		if err != nil {
			return fmt.Errorf("send Discord message to channel %s: %w", channelID, err)
		}
	}
	return nil
}

func commandText(message string) string {
	message = strings.TrimSpace(message)
	if message == "/echo" {
		return ""
	}
	if strings.HasPrefix(message, "/echo ") {
		payload := strings.TrimSpace(strings.TrimPrefix(message, "/echo "))
		if strings.HasPrefix(payload, `"`) {
			if end := strings.Index(payload[1:], `"`); end >= 0 {
				return payload[1 : end+1]
			}
		}
		return payload
	}
	if strings.HasPrefix(message, "/me ") {
		return "*" + strings.TrimSpace(strings.TrimPrefix(message, "/me ")) + "*"
	}
	return message
}

func splitMessage(message string, limit int) []string {
	if message == "" {
		return nil
	}
	if limit < 1 {
		limit = discordMessageLimit
	}
	chunks := make([]string, 0, utf8.RuneCountInString(message)/limit+1)
	runes := []rune(message)
	for len(runes) > 0 {
		end := min(len(runes), limit)
		chunks = append(chunks, string(runes[:end]))
		runes = runes[end:]
	}
	return chunks
}

func (a *Adapter) ResolveChannel(ctx context.Context, name string) (platform.Channel, error) {
	if err := ctx.Err(); err != nil {
		return platform.Channel{}, err
	}
	name = strings.TrimSpace(strings.TrimPrefix(name, "#"))
	if name == "" {
		return platform.Channel{}, fmt.Errorf("resolve Discord channel: name is empty")
	}
	if a.session.State == nil {
		return platform.Channel{}, fmt.Errorf("resolve Discord channel: state is not ready")
	}
	if channel, err := a.session.State.Channel(name); err == nil {
		return platform.Channel{ID: channel.ID, Name: channel.Name}, nil
	}

	state := a.session.State
	state.RLock()
	defer state.RUnlock()
	for _, guild := range state.Guilds {
		for _, channel := range guild.Channels {
			if strings.EqualFold(channel.Name, name) {
				return platform.Channel{ID: channel.ID, Name: channel.Name}, nil
			}
		}
	}
	return platform.Channel{}, fmt.Errorf("Discord channel %q was not found in the bot's cached servers", name)
}

func (a *Adapter) BotUser() platform.User {
	state := a.session.State
	if state == nil {
		return platform.User{}
	}
	state.RLock()
	defer state.RUnlock()
	if state.User == nil {
		return platform.User{}
	}
	return platform.User{ID: state.User.ID, Username: state.User.Username}
}

func (a *Adapter) DebugChannel() platform.Channel {
	return platform.Channel{ID: a.debugChannelID}
}

// ListUsers relies on message events to register users lazily. This avoids
// requesting Discord's privileged guild-members intent just to seed the cache.
func (*Adapter) ListUsers(context.Context) ([]platform.User, error) { return nil, nil }

func (a *Adapter) SettingsURL() string { return a.settingsURL }

func (*Adapter) KeepAlive(context.Context) error { return nil }

func (a *Adapter) messageFromEvent(event *discordgo.MessageCreate) (platform.Message, bool) {
	if event == nil || event.Message == nil || event.Author == nil {
		return platform.Message{}, false
	}
	channelName := ""
	if channel, err := a.session.State.Channel(event.ChannelID); err == nil {
		channelName = channel.Name
	}
	replyToID := ""
	if event.MessageReference != nil {
		replyToID = event.MessageReference.MessageID
	}
	return platform.Message{
		AdapterID: adapterID,
		ID:        event.ID,
		Channel:   platform.Channel{ID: event.ChannelID, Name: channelName},
		User:      platform.User{ID: event.Author.ID, Username: event.Author.Username},
		Text:      event.Content,
		ReplyToID: replyToID,
		IsBot:     event.Author.Bot,
		IsDirect:  event.GuildID == "",
	}, true
}
