package mastodon

import (
	"time"

	"github.com/EmissarySocial/emissary/model"
	"github.com/EmissarySocial/emissary/server"
	"github.com/EmissarySocial/emissary/service"
	"github.com/benpate/data"
	"github.com/benpate/derp"
	"github.com/benpate/toot"
	"github.com/benpate/toot/object"
	"github.com/benpate/toot/txn"
	"github.com/benpate/uri"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

/******************************************
 * Mastodon Collections
 *
 * Emissary serves the admin's synced Starter Packs as
 * read-only Collections, and only while Starter Packs
 * are switched on.  Creating and editing them is not
 * supported here.
 * https://docs.joinmastodon.org/methods/collections/
 ******************************************/

// collectionsDefaultLimit is the page size when a client asks for none
const collectionsDefaultLimit = 40

// collectionsMaxLimit is the most Collections returned in one page
const collectionsMaxLimit = 80

// GetCollection implements the Mastodon "view a collection" endpoint
func GetCollection(serverFactory *server.Factory) func(model.Authorization, txn.GetCollection) (object.CollectionWithAccounts, error) {

	const location = "handler.mastodon.GetCollection"

	return func(_ model.Authorization, t txn.GetCollection) (object.CollectionWithAccounts, error) {

		// Get the Domain factory and a database session for this request
		factory, session, cancel, err := collectionsSession(serverFactory, t.Host)

		if err != nil {
			return object.CollectionWithAccounts{}, derp.Wrap(err, location, "Opening session")
		}

		defer cancel()

		// RULE: Starter Packs must be switched on
		if !factory.Domain().Cached().StarterPacks {
			return object.CollectionWithAccounts{}, derp.NotFound(location, "Collection not found", t.ID)
		}

		// Load the Starter Pack named in the URL
		starterPackID, err := primitive.ObjectIDFromHex(t.ID)

		if err != nil {
			return object.CollectionWithAccounts{}, derp.NotFound(location, "Collection not found", t.ID)
		}

		starterPack := model.NewStarterPack()

		if err := factory.StarterPack().LoadByID(session, starterPackID, &starterPack); err != nil {
			return object.CollectionWithAccounts{}, derp.Wrap(err, location, "Loading collection", t.ID)
		}

		// RULE: A pack that has never synced has nothing to show yet
		if !starterPack.IsSynced() {
			return object.CollectionWithAccounts{}, derp.NotFound(location, "Collection not found", t.ID)
		}

		// Describe the pack and every account in it
		host := factory.Host()
		accountIDs := starterPackAccountIDs(factory, session, starterPack)
		authorID := starterPackAuthorID(factory, session, starterPack)

		// Load each account's full profile, with its counts, and use what the pack saved for any that won't load
		accounts := loadRemoteAccounts(factory.ActivityStream().AppClient(), factory, session, starterPack.ActorIDs())

		for index, account := range starterPack.Accounts {
			if accounts[index].DisplayName == "" {
				accounts[index] = starterPackAccount(account, accountIDs[index], host)
			}
		}

		// Stars of the show
		return object.CollectionWithAccounts{
			Collection: starterPackCollection(starterPack, authorID, accountIDs, host),
			Accounts:   accounts,
		}, nil
	}
}

// GetAccount_Collections implements the Mastodon "view an account's collections" endpoint
func GetAccount_Collections(serverFactory *server.Factory) func(model.Authorization, txn.GetAccount_Collections) (object.Collections, toot.PageInfo, error) {

	const location = "handler.mastodon.GetAccount_Collections"

	return func(_ model.Authorization, t txn.GetAccount_Collections) (object.Collections, toot.PageInfo, error) {

		result, err := accountCollections(serverFactory, t.Host, t.AccountID, t.Limit, t.Offset, (*service.StarterPack).QueryByAuthor)

		if err != nil {
			return object.Collections{}, toot.PageInfo{}, derp.Wrap(err, location, "Loading collections", t.AccountID)
		}

		// Curated with care
		return object.Collections{Collections: result}, toot.PageInfo{}, nil
	}
}

// GetAccount_InCollections implements the Mastodon "view collections an account is in" endpoint
func GetAccount_InCollections(serverFactory *server.Factory) func(model.Authorization, txn.GetAccount_InCollections) (object.Collections, toot.PageInfo, error) {

	const location = "handler.mastodon.GetAccount_InCollections"

	return func(_ model.Authorization, t txn.GetAccount_InCollections) (object.Collections, toot.PageInfo, error) {

		result, err := accountCollections(serverFactory, t.Host, t.AccountID, t.Limit, t.Offset, (*service.StarterPack).QueryByAccount)

		if err != nil {
			return object.Collections{}, toot.PageInfo{}, derp.Wrap(err, location, "Loading collections", t.AccountID)
		}

		// Where's Waldo?
		return object.Collections{Collections: result}, toot.PageInfo{}, nil
	}
}

// accountCollections returns one page of the synced Starter Packs that the query finds for an account
func accountCollections(serverFactory *server.Factory, hostname string, accountID string, limit int, offset int, query func(*service.StarterPack, data.Session, string, int64) ([]model.StarterPack, error)) ([]object.Collection, error) {

	const location = "handler.mastodon.accountCollections"

	// Get the Domain factory and a database session for this request
	factory, session, cancel, err := collectionsSession(serverFactory, hostname)

	if err != nil {
		return nil, derp.Wrap(err, location, "Opening session")
	}

	defer cancel()

	// RULE: Starter Packs switched off means no Collections, and clients still draw the profile
	if !factory.Domain().Cached().StarterPacks {
		return []object.Collection{}, nil
	}

	// Find the account's actor URL
	actorURL, err := resolveAccountURL(factory, session, accountID)

	if err != nil {
		return nil, derp.Wrap(err, location, "Resolving account", accountID)
	}

	// Load enough packs to reach the end of the requested page
	limit, offset = collectionsPage(limit, offset)
	starterPacks, err := query(factory.StarterPack(), session, actorURL, int64(offset+limit))

	if err != nil {
		return nil, derp.Wrap(err, location, "Loading starter packs", actorURL)
	}

	// Describe the packs on this page
	host := factory.Host()
	result := make([]object.Collection, 0, limit)

	for _, starterPack := range starterPacks[min(offset, len(starterPacks)):] {
		accountIDs := starterPackAccountIDs(factory, session, starterPack)
		authorID := starterPackAuthorID(factory, session, starterPack)
		result = append(result, starterPackCollection(starterPack, authorID, accountIDs, host))
	}

	// Page turner
	return result, nil
}

// collectionsSession returns the Domain factory for a hostname and a database session for it
func collectionsSession(serverFactory *server.Factory, hostname string) (*service.Factory, data.Session, func(), error) {

	const location = "handler.mastodon.collectionsSession"

	// Get the Domain factory for this request
	factory, err := serverFactory.ByHostname(hostname)

	if err != nil {
		return nil, nil, nil, derp.Wrap(err, location, "Unrecognized Domain")
	}

	// Get a database session for this request
	session, cancel, err := factory.Session(time.Minute)

	if err != nil {
		return nil, nil, nil, derp.Wrap(err, location, "Creating session")
	}

	// Ready, set, go
	return factory, session, cancel, nil
}

// collectionsPage clamps a requested page to sensible bounds
func collectionsPage(limit int, offset int) (int, int) {

	if limit <= 0 {
		limit = collectionsDefaultLimit
	}

	return min(limit, collectionsMaxLimit), max(offset, 0)
}

// starterPackAuthorID returns the Mastodon account ID of the pack's author, or empty when it has none
func starterPackAuthorID(factory *service.Factory, session data.Session, starterPack model.StarterPack) string {

	if starterPack.AuthorID == "" {
		return ""
	}

	return collectionAccountID(factory, session, starterPack.AuthorID)
}

// starterPackAccountIDs returns the Mastodon account ID of every account in the pack, in order
func starterPackAccountIDs(factory *service.Factory, session data.Session, starterPack model.StarterPack) []string {

	result := make([]string, 0, len(starterPack.Accounts))

	for _, account := range starterPack.Accounts {
		result = append(result, collectionAccountID(factory, session, account.ActorID))
	}

	return result
}

// collectionAccountID returns the Mastodon account ID for an actor URL
func collectionAccountID(factory *service.Factory, session data.Session, actorURL string) string {

	// Only an actor on this server can be a local User, so skip the lookup for everyone else
	if uri.Hostname(actorURL) != factory.Hostname() {
		return model.EncodeRemoteAccountID(actorURL)
	}

	return resolveAccountID(factory, session, actorURL)
}

// starterPackCollection maps a Starter Pack to a Mastodon Collection, given the Mastodon IDs of its author and accounts
func starterPackCollection(starterPack model.StarterPack, authorID string, accountIDs []string, host string) object.Collection {

	syncDate := model.MastodonDate(time.Unix(starterPack.SyncDate, 0))

	// Every account was accepted when the pack's author listed it
	items := make([]object.CollectionItem, 0, len(accountIDs))

	for _, accountID := range accountIDs {
		items = append(items, object.CollectionItem{
			ID:        accountID,
			State:     "accepted",
			AccountID: accountID,
			CreatedAt: syncDate,
		})
	}

	// Tag the pack with its first interest, if it has one
	tag := object.ShallowTag{}

	if len(starterPack.InterestValues) > 0 {
		name := starterPack.InterestValues[0]
		tag = object.ShallowTag{Name: name, URL: apiHashtagURL(host, name)}
	}

	// The pack lives on its source website, which is also where people can see it
	return object.Collection{
		ID:           starterPack.StarterPackID.Hex(),
		URI:          starterPack.URL,
		Name:         starterPack.Title(),
		Description:  starterPack.Summary,
		AccountID:    authorID,
		Discoverable: true,
		URL:          starterPack.URL,
		ItemCount:    len(items),
		Tag:          tag,
		Items:        items,
		CreatedAt:    model.MastodonDate(time.UnixMilli(starterPack.CreateDate)),
		UpdatedAt:    syncDate,
	}
}

// starterPackAccount maps one account in a Starter Pack to a Mastodon Account with the provided ID
func starterPackAccount(account model.StarterPackAccount, accountID string, host string) object.Account {
	result := model.RemoteActorAccount(account.ActorID, account.Name, account.IconURL, time.Time{}, host)
	result.ID = accountID
	return result
}
