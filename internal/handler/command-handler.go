package handler

import (
	"context"
	"log"

	"github.com/pyrousnet/pyrous-gobot/internal/handler/commands"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

func (h *Handler) HandleCommand(ctx context.Context, message platform.Message) error {
	cmds := commands.NewCommands(h.Settings, h.Adapter, h.Cache, h.Pubsub)
	sender := message.User.Username
	if sender == "" {
		sender = message.User.ID
	}
	bc, err := cmds.NewBotCommand(message.Text, sender)
	if err != nil {
		return h.SendErrorResponse(ctx, message, err.Error())
	}
	bc.ResponseChannel = h.ResponseChannel
	if bc.ReplyChannel == nil || bc.ReplyChannel.ID == "" {
		channel, resolveErr := h.Adapter.ResolveChannel(ctx, message.Channel.ID)
		if resolveErr != nil {
			return h.SendErrorResponse(ctx, message, resolveErr.Error())
		}
		bc.ReplyChannel = &channel
	}
	bc.Shutdown = h.Shutdown

	if err := cmds.CallCommand(bc); err != nil {
		log.Printf("Error executing command: %v", err)
		return h.SendErrorResponse(ctx, message, err.Error())
	}
	return nil
}
