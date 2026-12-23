package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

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

	// Add platform adapters here. Each adapter gets its own handler and scoped
	// cache while sharing the bot's configured backing store.
	adapters := []platform.Adapter{mattermost.New(mmClient)}
	registry, err := platform.NewRegistry(adapters...)
	if err != nil {
		log.Fatalln(err.Error())
	}

	botCache := cache.GetCachingMechanism(cfg.Server.CACHE_URI)
	botPubsub := pubsub.GetPubsub(cfg.Server.CACHE_URI)
	handlers := make(map[string]platform.Handler, len(adapters))
	commandHandlers := make(map[string]*handler.Handler, len(adapters))
	for _, adapter := range registry.Adapters() {
		adapterCache := platform.NewScopedCache(botCache, adapter.ID())
		adapterPubsub := pubsub.NewScoped(botPubsub, adapter.ID())
		botHandler, handlerErr := handler.NewHandler(adapter, adapterCache, adapterPubsub)
		if handlerErr != nil {
			log.Fatalln(handlerErr.Error())
		}
		handlers[adapter.ID()] = botHandler.HandleMessage
		commandHandlers[adapter.ID()] = botHandler
	}

	notifier := newSystemdNotifier()
	quit := make(chan bool)
	for _, botHandler := range commandHandlers {
		botHandler.Quit = quit
	}

	sigQuit := make(chan os.Signal, 1)
	signal.Notify(sigQuit, os.Interrupt, syscall.SIGTERM, syscall.SIGQUIT)
	go func() {
		<-sigQuit
		log.Print("Received signal, initiating graceful shutdown...")
		close(quit)
	}()

	run(registry, handlers, commandHandlers, notifier, quit)
}

func run(registry *platform.Registry, handlers map[string]platform.Handler, commandHandlers map[string]*handler.Handler, notifier *systemdNotifier, quit chan bool) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := registry.Run(ctx, handlers); err != nil {
			log.Printf("adapter runtime stopped: %v", err)
			select {
			case quit <- true:
			case <-ctx.Done():
			}
		}
	}()

	for _, adapter := range registry.Adapters() {
		adapter := adapter
		botHandler := commandHandlers[adapter.ID()]
		go func() {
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
		go commands.Scheduler(bc)
	}

	if notifier != nil {
		notifier.NotifyReady()
		notifier.StartWatchdog(ctx)
	}

	<-quit
	if notifier != nil {
		notifier.NotifyStopping()
	}
	cancel()
	wg.Wait()
	if notifier != nil {
		notifier.Close()
	}
	log.Print("Shutting down...")
	os.Exit(0)
}
