// Package platform defines the contract between chat transports and the bot.
// It contains no Mattermost- or Discord-specific types.
package platform

import "context"

type Channel struct {
	ID   string
	Name string
}

type User struct {
	ID       string
	Username string
}

type Message struct {
	AdapterID string
	ID        string
	Channel   Channel
	User      User
	Text      string
	ReplyToID string
	IsBot     bool
	IsDirect  bool
}

type Response struct {
	AdapterID      string
	ReplyChannelId string
	Message        string
	Type           string
	UserId         string
	ReplyToID      string
	Shutdown       context.CancelFunc
	Seq            uint64
}

type Handler func(context.Context, Message) error

// Adapter owns one chat platform connection. Each adapter has a stable ID so
// replies and persistent state can be routed and namespaced when several
// platforms run in the same process. Run must stop promptly when its context
// is cancelled so the registry can shut all adapters down together.
type Adapter interface {
	ID() string
	Run(context.Context, Handler) error
	Send(context.Context, Response) error
	ResolveChannel(context.Context, string) (Channel, error)
	BotUser() User
	DebugChannel() Channel
	ListUsers(context.Context) ([]User, error)
	SettingsURL() string
	KeepAlive(context.Context) error
}
