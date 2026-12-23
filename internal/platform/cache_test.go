package platform

import (
	"reflect"
	"testing"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
)

func TestScopedCachesKeepAdapterStateSeparate(t *testing.T) {
	base := cache.GetLocalCache()
	base.CleanAll()
	mattermost := NewScopedCache(base, "mattermost")
	discord := NewScopedCache(base, "discord")

	mattermost.Put("user-ben", "Mattermost user")
	discord.Put("user-ben", "Discord user")

	if got, _, _ := mattermost.Get("user-ben"); got != "Mattermost user" {
		t.Fatalf("Mattermost value = %v", got)
	}
	if got, _, _ := discord.Get("user-ben"); got != "Discord user" {
		t.Fatalf("Discord value = %v", got)
	}
	if got, err := mattermost.GetKeys("user-"); err != nil || !reflect.DeepEqual(got, []string{"user-ben"}) {
		t.Fatalf("Mattermost keys = %v, error = %v", got, err)
	}

	mattermost.CleanAll()
	if _, ok, _ := mattermost.Get("user-ben"); ok {
		t.Fatal("Mattermost value remains after scoped CleanAll")
	}
	if got, ok, _ := discord.Get("user-ben"); !ok || got != "Discord user" {
		t.Fatalf("Discord value was affected by Mattermost CleanAll: %v, %t", got, ok)
	}
}

func TestMattermostKeepsLegacyNamespaceWithoutFallbackResurrection(t *testing.T) {
	base := cache.GetLocalCache()
	base.CleanAll()
	base.Put("user-ben", "existing value")
	mattermost := NewScopedCache(base, "mattermost")

	if got, ok, err := mattermost.Get("user-ben"); err != nil || !ok || got != "existing value" {
		t.Fatalf("Get() = %v, %t, %v; want existing value", got, ok, err)
	}
	if got, err := mattermost.GetKeys("user-"); err != nil || !reflect.DeepEqual(got, []string{"user-ben"}) {
		t.Fatalf("GetKeys() = %v, %v; want legacy user key", got, err)
	}

	base.Put("user-ben", "expired legacy state")
	mattermost.Put("user-ben", "current state")
	mattermost.Clean("user-ben")
	if _, ok, err := mattermost.Get("user-ben"); err != nil || ok {
		t.Fatalf("Get() after scoped value expires = (%v, %t, %v); stale legacy state must not return", nil, ok, err)
	}
}

func TestMattermostCleanAllRemovesLegacyKeysWithoutRemovingOtherAdapters(t *testing.T) {
	base := cache.GetLocalCache()
	base.CleanAll()
	base.Put("legacy-user", "old Mattermost state")
	mattermost := NewScopedCache(base, "mattermost")
	discord := NewScopedCache(base, "discord")
	mattermost.Put("user", "Mattermost state")
	discord.Put("user", "Discord state")
	base.Put("unrelated-platform:discord:user", "not in namespace")
	other := NewScopedCache(base, "other")
	other.Put("user", "Other platform state")

	mattermost.CleanAll()

	if _, ok, _ := mattermost.Get("legacy-user"); ok {
		t.Fatal("legacy Mattermost key remains after CleanAll")
	}
	if _, ok, _ := mattermost.Get("user"); ok {
		t.Fatal("scoped Mattermost key remains after CleanAll")
	}
	if got, ok, _ := discord.Get("user"); !ok || got != "Discord state" {
		t.Fatalf("Discord state after Mattermost CleanAll = %v, %t", got, ok)
	}
	base.Put("unrelated-platform:discord:user", "not in namespace")
	discord.CleanAll()
	if _, ok, _ := base.Get("unrelated-platform:discord:user"); !ok {
		t.Fatal("Discord CleanAll removed a key outside its namespace")
	}
}
