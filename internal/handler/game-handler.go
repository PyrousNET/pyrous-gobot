package handler

import (
	"context"
	"log"

	"github.com/pyrousnet/pyrous-gobot/internal/handler/games"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

func (h *Handler) HandleGame(ctx context.Context, message platform.Message) error {
	gms := games.NewGames(h.Settings, h.Adapter, h.Cache)
	sender := message.User.Username
	if sender == "" {
		sender = message.User.ID
	}
	bg, err := gms.NewBotGame(message.Text, sender)
	if err != nil {
		return h.SendErrorResponse(ctx, message, err.Error())
	}
	bg.ResponseChannel = h.ResponseChannel
	channel, err := h.Adapter.ResolveChannel(ctx, message.Channel.ID)
	if err != nil {
		return h.SendErrorResponse(ctx, message, err.Error())
	}
	bg.ReplyChannel = &channel
	err = gms.CallGame(bg)
	if err != nil {
		log.Printf("error executing game: %v", err)
		return h.SendErrorResponse(ctx, message, err.Error())
	}
	return nil
}
