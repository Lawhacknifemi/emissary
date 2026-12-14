package mastodon

import (
	"testing"

	"github.com/EmissarySocial/emissary/model"
	"github.com/benpate/rosetta/sliceof"
	"github.com/stretchr/testify/require"
)

// TestCollectionsPage clamps the page size and offset to sensible bounds
func TestCollectionsPage(t *testing.T) {

	check := func(limit int, offset int, wantLimit int, wantOffset int) {
		gotLimit, gotOffset := collectionsPage(limit, offset)
		require.Equal(t, wantLimit, gotLimit)
		require.Equal(t, wantOffset, gotOffset)
	}

	check(0, 0, collectionsDefaultLimit, 0)
	check(10, 5, 10, 5)
	check(80, 0, 80, 0)
	check(500, -3, collectionsMaxLimit, 0)
}

// TestStarterPackCollection maps a synced Starter Pack to a Mastodon Collection
func TestStarterPackCollection(t *testing.T) {

	starterPack := model.NewStarterPack()
	starterPack.URL = "https://fedidevs.com/s/MTA0Mg/"
	starterPack.Name = "Furry DJs"
	starterPack.Summary = "Trance & techno"
	starterPack.SetInterests("#Music dj")
	starterPack.SyncDate = 1700000000
	starterPack.CreateDate = 1600000000000
	starterPack.Accounts = sliceof.Object[model.StarterPackAccount]{
		{ActorID: "https://djs.social/users/bara", Name: "Bara", IconURL: "https://djs.social/bara.png"},
		{ActorID: "https://djs.social/users/kit", Name: "Kit"},
	}

	collection := starterPackCollection(starterPack, "author-id", []string{"bara-id", "kit-id"}, "https://local.example")

	require.Equal(t, starterPack.StarterPackID.Hex(), collection.ID)
	require.Equal(t, "https://fedidevs.com/s/MTA0Mg/", collection.URI)
	require.Equal(t, "https://fedidevs.com/s/MTA0Mg/", collection.URL)
	require.Equal(t, "Furry DJs", collection.Name)
	require.Equal(t, "Trance & techno", collection.Description)
	require.Equal(t, "author-id", collection.AccountID)
	require.False(t, collection.Local)
	require.True(t, collection.Discoverable)
	require.Equal(t, 2, collection.ItemCount)
	require.Equal(t, "music", collection.Tag.Name)
	require.Equal(t, "https://local.example/tags/music", collection.Tag.URL)
	require.Equal(t, "2020-09-13T12:26:40.000Z", collection.CreatedAt)
	require.Equal(t, "2023-11-14T22:13:20.000Z", collection.UpdatedAt)

	// Every account is an accepted item, keyed by its Mastodon ID
	require.Len(t, collection.Items, 2)
	require.Equal(t, "bara-id", collection.Items[0].ID)
	require.Equal(t, "bara-id", collection.Items[0].AccountID)
	require.Equal(t, "accepted", collection.Items[0].State)
	require.Equal(t, "kit-id", collection.Items[1].AccountID)
}

// TestStarterPackCollection_NoInterests leaves the tag empty when the pack has no interests
func TestStarterPackCollection_NoInterests(t *testing.T) {

	starterPack := model.NewStarterPack()
	starterPack.URL = "https://fedidevs.com/s/empty/"

	collection := starterPackCollection(starterPack, "", nil, "https://local.example")

	require.Equal(t, "https://fedidevs.com/s/empty/", collection.Name)
	require.Empty(t, collection.Tag.Name)
	require.NotNil(t, collection.Items)
	require.Zero(t, collection.ItemCount)
}

// TestStarterPackAccount maps a pack's account to a Mastodon Account with the provided ID
func TestStarterPackAccount(t *testing.T) {

	account := starterPackAccount(model.StarterPackAccount{
		ActorID: "https://djs.social/users/bara",
		Name:    "Bara",
		IconURL: "https://djs.social/bara.png",
	}, "bara-id", "https://local.example")

	require.Equal(t, "bara-id", account.ID)
	require.Equal(t, "bara@djs.social", account.Acct)
	require.Equal(t, "Bara", account.DisplayName)
	require.Equal(t, "https://djs.social/bara.png", account.Avatar)
	require.Equal(t, "https://djs.social/users/bara", account.URL)
}
