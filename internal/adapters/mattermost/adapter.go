// Package mattermost adapts Mattermost events and APIs to the bot platform
// contract.
package mattermost

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/pyrousnet/pyrous-gobot/internal/mmclient"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

const adapterID = "mattermost"

type Adapter struct {
	client *mmclient.MMClient
}

func New(client *mmclient.MMClient) *Adapter { return &Adapter{client: client} }

func (a *Adapter) ID() string { return adapterID }

func (a *Adapter) SettingsURL() string { return a.client.SettingsUrl }

func (a *Adapter) BotUser() platform.User {
	return platform.User{ID: a.client.BotUser.Id, Username: a.client.BotUser.Username}
}

func (a *Adapter) DebugChannel() platform.Channel {
	return platform.Channel{ID: a.client.DebuggingChannel.Id, Name: a.client.DebuggingChannel.Name}
}

func (a *Adapter) ResolveChannel(ctx context.Context, name string) (platform.Channel, error) {
	channel, _, err := a.client.Client.GetChannel(ctx, name, "")
	if err != nil {
		channel, _, err = a.client.Client.GetChannelByName(ctx, name, a.client.BotTeam.Id, "")
	}
	if err != nil {
		return platform.Channel{}, err
	}
	return platform.Channel{ID: channel.Id, Name: channel.Name}, nil
}

func (a *Adapter) ListUsers(ctx context.Context) ([]platform.User, error) {
	ids, _, err := a.client.Client.GetKnownUsers(ctx)
	if err != nil {
		return nil, err
	}
	users := make([]platform.User, 0, len(ids))
	for _, id := range ids {
		user, _, userErr := a.client.Client.GetUser(ctx, id, "")
		if userErr != nil {
			return nil, userErr
		}
		users = append(users, platform.User{ID: user.Id, Username: user.Username})
	}
	return users, nil
}

func (a *Adapter) KeepAlive(ctx context.Context) error {
	status, _, err := a.client.Client.GetUserStatus(ctx, a.client.BotUser.Id, "")
	if err != nil {
		return err
	}
	status.Status = "online"
	_, _, err = a.client.Client.UpdateUserStatus(ctx, a.client.BotUser.Id, status)
	return err
}

func (a *Adapter) Send(ctx context.Context, response platform.Response) error {
	switch response.Type {
	case "post":
		_, _, err := a.client.Client.CreatePost(ctx, &model.Post{
			ChannelId: response.ReplyChannelId,
			Message:   response.Message,
			RootId:    response.ReplyToID,
		})
		return err
	case "command":
		command := response.Message
		parts := strings.Fields(command)
		if len(parts) == 0 {
			return nil
		}
		if parts[0] != "/echo" && !strings.HasPrefix(parts[0], "/") {
			command = "/echo " + command
		}
		if response.UserId != "" {
			direct, _, err := a.client.Client.CreateDirectChannel(ctx, a.client.BotUser.Id, response.UserId)
			if err == nil && direct != nil && direct.Id == response.ReplyChannelId {
				if strings.HasPrefix(command, "/") {
					quoted := strings.Split(command, "\"")
					if len(quoted) > 1 && quoted[1] != "" {
						command = quoted[1]
					}
				}
				_, _, err = a.client.Client.ExecuteCommandWithTeam(ctx, direct.Id, a.client.BotTeam.Id, command)
				return err
			}
		}
		_, _, err := a.client.Client.ExecuteCommand(ctx, response.ReplyChannelId, command)
		return err
	case "dm":
		channel, _, err := a.client.Client.CreateDirectChannel(ctx, a.client.BotUser.Id, response.UserId)
		if err != nil {
			return fmt.Errorf("open direct message: %w", err)
		}
		if strings.HasPrefix(response.Message, "/") {
			_, _, err = a.client.Client.ExecuteCommandWithTeam(ctx, channel.Id, a.client.BotTeam.Id, response.Message)
			return err
		}
		_, _, err = a.client.Client.CreatePost(ctx, &model.Post{ChannelId: channel.Id, Message: response.Message})
		return err
	case "shutdown":
		channel, _, err := a.client.Client.CreateDirectChannel(ctx, a.client.BotUser.Id, response.UserId)
		if err != nil {
			return fmt.Errorf("open shutdown direct message: %w", err)
		}
		if _, _, err = a.client.Client.CreatePost(ctx, &model.Post{ChannelId: channel.Id, Message: response.Message}); err != nil {
			return err
		}
		return a.client.SendMsgToChannel("Awe, Crap!", response.ReplyChannelId, &model.Post{})
	default:
		return fmt.Errorf("unsupported Mattermost response type %q", response.Type)
	}
}

type sessionState struct {
	connectionID string
	lastSequence int64
}

func (a *Adapter) Run(ctx context.Context, handler platform.Handler) error {
	state := &sessionState{}
	attempt := 0
	for ctx.Err() == nil {
		ws, resumed, err := a.establish(state)
		if err != nil {
			delay := backoffDelay(attempt)
			log.Printf("failed to connect to Mattermost websocket: %v; retrying in %s", err, delay)
			attempt++
			if !sleepWithContext(ctx, delay) {
				return nil
			}
			continue
		}

		attempt = 0
		if resumed {
			log.Printf("resumed Mattermost websocket session at seq=%d", state.lastSequence)
		} else {
			log.Print("connected new Mattermost websocket session")
		}
		err = a.runSession(ctx, ws, handler, state)
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return nil
		}
		if err != nil {
			log.Printf("Mattermost websocket session ended: %v", err)
		}
		delay := backoffDelay(attempt)
		attempt++
		if !sleepWithContext(ctx, delay) {
			return nil
		}
	}
	return nil
}

func (a *Adapter) establish(state *sessionState) (*model.WebSocketClient, bool, error) {
	if state.connectionID != "" && state.lastSequence > 0 {
		ws, err := a.client.NewReliableWebSocketClient(state.connectionID, state.lastSequence)
		if err == nil {
			return ws, true, nil
		}
		log.Printf("failed to resume Mattermost websocket connection_id=%s: %v; starting a clean session", state.connectionID, err)
	}
	ws, err := a.client.NewWebSocketClient()
	if err != nil {
		return nil, false, err
	}
	state.connectionID = ""
	state.lastSequence = 0
	return ws, false, nil
}

func (a *Adapter) runSession(ctx context.Context, ws *model.WebSocketClient, handler platform.Handler, state *sessionState) error {
	ws.Listen()
	defer ws.Close()
	pool := newEventWorkerPool(100)
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go drainResponses(sessionCtx, ws)
	go cancelOnPingTimeout(sessionCtx, ws.PingTimeoutChannel, cancel)
	for {
		select {
		case <-ctx.Done():
			cancel()
			pool.wait()
			return ctx.Err()
		case <-sessionCtx.Done():
			pool.wait()
			if err := ctx.Err(); err != nil {
				return err
			}
			return errors.New("Mattermost websocket heartbeat timeout")
		case event, ok := <-ws.EventChannel:
			if !ok {
				cancel()
				pool.wait()
				if ws.ListenError != nil {
					return fmt.Errorf("Mattermost websocket listener: %w", ws.ListenError)
				}
				return errors.New("Mattermost websocket event channel closed")
			}
			if event == nil {
				continue
			}
			if seq := event.GetSequence(); seq > 0 {
				state.lastSequence = seq
			}
			if event.EventType() == model.WebsocketEventHello {
				if id, ok := event.GetData()["connection_id"].(string); ok && id != "" {
					state.connectionID = id
				}
				continue
			}
			message, ok := a.messageFromEvent(event)
			if !ok {
				continue
			}
			pool.submit(sessionCtx, func() {
				if err := handler(sessionCtx, message); err != nil {
					log.Printf("Mattermost message handler: %v", err)
				}
			})
		}
	}
}

func cancelOnPingTimeout(ctx context.Context, pingTimeout <-chan bool, cancel context.CancelFunc) {
	select {
	case <-ctx.Done():
	case <-pingTimeout:
		cancel()
	}
}

func (a *Adapter) messageFromEvent(event *model.WebSocketEvent) (platform.Message, bool) {
	if event.EventType() != model.WebsocketEventPosted {
		return platform.Message{}, false
	}
	postJSON, ok := event.GetData()["post"].(string)
	if !ok {
		return platform.Message{}, false
	}
	post := a.client.PostFromJson(strings.NewReader(postJSON))
	if post == nil {
		return platform.Message{}, false
	}
	channelID := event.GetBroadcast().ChannelId
	if channelID == "" {
		channelID = post.ChannelId
	}
	username, _ := event.GetData()["sender_name"].(string)
	username = strings.TrimLeft(username, "@")
	return platform.Message{
		AdapterID: adapterID,
		ID:        post.Id,
		Channel:   platform.Channel{ID: channelID},
		User:      platform.User{ID: post.UserId, Username: username},
		Text:      post.Message,
		ReplyToID: post.RootId,
		IsBot:     post.UserId == a.client.BotUser.Id,
	}, true
}

type eventWorkerPool struct {
	semaphore chan struct{}
	wg        sync.WaitGroup
}

func newEventWorkerPool(max int) *eventWorkerPool {
	return &eventWorkerPool{semaphore: make(chan struct{}, max)}
}

func (p *eventWorkerPool) submit(ctx context.Context, task func()) bool {
	select {
	case p.semaphore <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	p.wg.Add(1)
	go func() {
		defer func() { <-p.semaphore; p.wg.Done() }()
		task()
	}()
	return true
}

func (p *eventWorkerPool) wait() { p.wg.Wait() }

func drainResponses(ctx context.Context, ws *model.WebSocketClient) {
	for {
		select {
		case <-ctx.Done():
			return
		case response, ok := <-ws.ResponseChannel:
			if !ok {
				return
			}
			if response != nil && response.Status != model.StatusOk {
				log.Printf("Mattermost websocket response status=%s error=%s", response.Status, response.Error)
			}
		}
	}
}

func backoffDelay(attempt int) time.Duration {
	const base, maximum = time.Second, 30 * time.Second
	power := math.Pow(2, float64(attempt))
	delay := maximum
	if power < float64(maximum/base) {
		delay = time.Duration(power) * base
	}
	return delay + time.Duration(rand.Int63n(int64(base)))
}

func sleepWithContext(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
