package service

import (
	"context"
	"testing"

	"github.com/EmissarySocial/emissary/model"
	querysync "github.com/EmissarySocial/emissary/queries/sync"
	"github.com/benpate/hannibal/streams"
	"github.com/benpate/hannibal/vocab"
	"github.com/stretchr/testify/require"
)

// TestStarterPack_Sync copies a Collection, then keeps that good copy when the Collection breaks
func TestStarterPack_Sync(t *testing.T) {

	database := newDomainTestDatabase(t)
	require.NoError(t, querysync.StarterPack(context.Background(), database))
	session := newStreamTokenSession(t, database)

	client := starterPackClient{actors: map[string]map[string]any{
		"https://fedidevs.com/s/MTA0Mg/": {
			vocab.PropertyID:           "https://fedidevs.com/s/MTA0Mg/",
			vocab.PropertyType:         vocab.CoreTypeCollection,
			vocab.PropertyName:         "Furry DJs",
			vocab.PropertySummary:      "<p>Trance &amp; techno</p>",
			vocab.PropertyAttributedTo: "https://djs.social/users/baralheia",
			vocab.PropertyItems:        []any{"https://djs.social/users/baralheia"},
		},
		"https://djs.social/users/baralheia": {
			vocab.PropertyID:                "https://djs.social/users/baralheia",
			vocab.PropertyType:              vocab.ActorTypePerson,
			vocab.PropertyName:              "Bara",
			vocab.PropertyPreferredUsername: "baralheia",
		},
	}}

	service := NewStarterPack()
	service.appClient = func() streams.Client { return client }

	starterPack := model.NewStarterPack()
	starterPack.URL = "https://fedidevs.com/s/MTA0Mg/"

	// A good sync copies the name, author, plain-text summary, and accounts
	require.NoError(t, service.Sync(session, &starterPack))

	saved := model.NewStarterPack()
	require.NoError(t, service.LoadByID(session, starterPack.StarterPackID, &saved))
	require.Equal(t, "Furry DJs", saved.Name)
	require.Equal(t, "Trance & techno", saved.Summary)
	require.Equal(t, "Bara", saved.AuthorName)
	require.Equal(t, "@baralheia@djs.social", saved.AuthorUsername)
	require.Len(t, saved.Accounts, 1)
	require.True(t, saved.IsSynced())
	require.Empty(t, saved.SyncError)

	// When the Collection disappears, the last good accounts stay and the reason is recorded
	delete(client.actors, "https://fedidevs.com/s/MTA0Mg/")
	require.NoError(t, service.Sync(session, &saved))

	broken := model.NewStarterPack()
	require.NoError(t, service.LoadByID(session, starterPack.StarterPackID, &broken))
	require.Len(t, broken.Accounts, 1)
	require.Equal(t, "Furry DJs", broken.Name)
	require.NotEmpty(t, broken.SyncError)

	// A Collection with no accounts would empty the copy, so it counts as broken too
	client.actors["https://fedidevs.com/s/MTA0Mg/"] = map[string]any{
		vocab.PropertyID:    "https://fedidevs.com/s/MTA0Mg/",
		vocab.PropertyType:  vocab.CoreTypeCollection,
		vocab.PropertyItems: []any{},
	}
	require.NoError(t, service.Sync(session, &broken))

	empty := model.NewStarterPack()
	require.NoError(t, service.LoadByID(session, starterPack.StarterPackID, &empty))
	require.Len(t, empty.Accounts, 1)
	require.Equal(t, "This address has no accounts to follow", empty.SyncError)
}

// TestStarterPack_QueryByAuthorAndAccount finds synced packs by who made them and by who is in them
func TestStarterPack_QueryByAuthorAndAccount(t *testing.T) {

	_, session := newOnboardingTest(t, true)
	service := NewStarterPack()

	// "first" and "second" share an author, and "unsynced" has never been copied
	first := saveTestStarterPack(t, session, "first", "tech", 2, true)
	first.AuthorID = "https://djs.social/users/curator"
	require.NoError(t, session.Collection("StarterPack").Save(&first, "test"))

	second := saveTestStarterPack(t, session, "second", "tech", 1, true)
	second.AuthorID = "https://djs.social/users/curator"
	require.NoError(t, session.Collection("StarterPack").Save(&second, "test"))

	unsynced := saveTestStarterPack(t, session, "unsynced", "tech", 3, false)
	unsynced.AuthorID = "https://djs.social/users/curator"
	require.NoError(t, session.Collection("StarterPack").Save(&unsynced, "test"))

	names := func(starterPacks []model.StarterPack, err error) []string {
		require.NoError(t, err)
		result := make([]string, 0, len(starterPacks))
		for _, starterPack := range starterPacks {
			result = append(result, starterPack.Name)
		}
		return result
	}

	// By author, in rank order, synced only, and capped
	require.Equal(t, []string{"second", "first"}, names(service.QueryByAuthor(session, "https://djs.social/users/curator", 10)))
	require.Equal(t, []string{"second"}, names(service.QueryByAuthor(session, "https://djs.social/users/curator", 1)))
	require.Empty(t, names(service.QueryByAuthor(session, "https://djs.social/users/nobody", 10)))

	// By account listed inside the pack
	require.Equal(t, []string{"first"}, names(service.QueryByAccount(session, "https://djs.social/users/first", 10)))
	require.Empty(t, names(service.QueryByAccount(session, "https://djs.social/users/unsynced", 10)))
}
