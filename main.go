package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/pyrousnet/pyrous-gobot/internal/adapters/discord"
	"github.com/pyrousnet/pyrous-gobot/internal/adapters/mattermost"
	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/handler"
	"github.com/pyrousnet/pyrous-gobot/internal/handler/commands"
	"github.com/pyrousnet/pyrous-gobot/internal/mmclient"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
	"github.com/pyrousnet/pyrous-gobot/internal/pubsub"
	"github.com/pyrousnet/pyrous-gobot/internal/settings"
)

func main() {
	env := os.Getenv("ENV")
	if env == "" {
		env = "dev"
	}
	cfg, err := settings.GetConfig(env)
	if err != nil {
		log.Fatalln(err.Error())
	}

	mmClient, err := mmclient.NewMMClient(cfg)
	if err != nil {
		log.Fatalln(err.Error())
	}

	// Each adapter gets its own handler and scoped cache while sharing the bot's
	// configured backing store.
	adapters := []platform.Adapter{mattermost.New(mmClient)}
	if token := os.Getenv("DISCORD_BOT_TOKEN"); token != "" {
		discordAdapter, adapterErr := discord.New(token, cfg.Bot.SETTINGS_URL, os.Getenv("DISCORD_DEBUG_CHANNEL_ID"))
		if adapterErr != nil {
			log.Fatalf("configure Discord adapter: %v", adapterErr)
		}
		adapters = append(adapters, discordAdapter)
	}
	registry, err := platform.NewRegistry(adapters...)
	if err != nil {
		log.Fatalln(err.Error())
	}

	botCache := cache.GetCachingMechanism(cfg.Server.CACHE_URI)
	botPubsub := pubsub.GetPubsub(cfg.Server.CACHE_URI)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handlers := make(map[string]platform.Handler, len(adapters))
	commandHandlers := make(map[string]*handler.Handler, len(adapters))
	for _, adapter := range registry.Adapters() {
		adapterCache := platform.NewScopedCache(botCache, adapter.ID())
		adapterPubsub := pubsub.NewScoped(botPubsub, adapter.ID())
		botHandler, handlerErr := handler.NewHandler(ctx, adapter, adapterCache, adapterPubsub)
		if handlerErr != nil {
			log.Fatalln(handlerErr.Error())
		}
		handlers[adapter.ID()] = botHandler.HandleMessage
		commandHandlers[adapter.ID()] = botHandler
	}

	notifier := newSystemdNotifier()
	for _, botHandler := range commandHandlers {
		botHandler.Shutdown = cancel
	}

	sigQuit := make(chan os.Signal, 1)
	signal.Notify(sigQuit, os.Interrupt, syscall.SIGTERM, syscall.SIGQUIT)
	go func() {
		select {
		case <-sigQuit:
			log.Print("Received signal, initiating graceful shutdown...")
			cancel()
		case <-ctx.Done():
		}
	}()

	run(ctx, cancel, registry, handlers, commandHandlers, notifier)
}

func run(ctx context.Context, cancel context.CancelFunc, registry *platform.Registry, handlers map[string]platform.Handler, commandHandlers map[string]*handler.Handler, notifier *systemdNotifier) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := registry.Run(ctx, handlers); err != nil {
			log.Printf("adapter runtime stopped: %v", err)
			cancel()
		}
	}()

	for _, adapter := range registry.Adapters() {
		adapter := adapter
		botHandler := commandHandlers[adapter.ID()]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				if err := adapter.KeepAlive(ctx); err != nil && ctx.Err() == nil {
					log.Printf("error keeping %s bot active: %v", adapter.ID(), err)
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(290 * time.Second):
				}
			}
		}()

		bc := commands.BotCommand{}
		bc.SetAdapter(adapter)
		bc.SetPubsub(botHandler.Pubsub)
		bc.SetCache(botHandler.Cache)
		bc.ResponseChannel = botHandler.ResponseChannel
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := commands.Scheduler(ctx, bc); err != nil && ctx.Err() == nil {
				log.Printf("%s reminder scheduler stopped: %v", adapter.ID(), err)
			}
		}()
	}

	if notifier != nil {
		notifier.NotifyReady()
		notifier.StartWatchdog(ctx)
	}

	<-ctx.Done()
	if notifier != nil {
		notifier.NotifyStopping()
	}
	cancel()
	wg.Wait()
	for _, botHandler := range commandHandlers {
		<-botHandler.Done
	}
	if notifier != nil {
		notifier.Close()
	}
	log.Print("Shutting down...")
	os.Exit(0)
}
