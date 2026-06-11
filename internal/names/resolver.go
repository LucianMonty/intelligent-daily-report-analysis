package names

import (
	"context"
	"log"
	"sync"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcontact "github.com/larksuite/oapi-sdk-go/v3/service/contact/v3"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// Resolver is the single authoritative source for openID → display name mapping.
// Resolution order per lookup:
//  1. In-memory cache (populated via PreloadChat or Seed)
//  2. Feishu Contact API (requires contact:user.base:readonly)
//  3. Raw open_id as last resort
type Resolver struct {
	client *lark.Client

	mu    sync.RWMutex
	cache map[string]string

	chatMu      sync.Mutex
	loadedChats map[string]struct{}
}

func New(client *lark.Client) *Resolver {
	return &Resolver{
		client:      client,
		cache:       make(map[string]string),
		loadedChats: make(map[string]struct{}),
	}
}

// Resolve returns the best available display name for openID.
func (r *Resolver) Resolve(ctx context.Context, openID string) string {
	if openID == "" {
		return "unknown"
	}
	if name, ok := r.get(openID); ok {
		return name
	}
	resp, err := r.client.Contact.User.Get(ctx,
		larkcontact.NewGetUserReqBuilder().
			UserId(openID).
			UserIdType(larkcontact.UserIdTypeOpenId).
			Build())
	if err != nil {
		log.Printf("names: contact API for %s: %v", openID, err)
		return openID
	}
	if resp.Code != 0 || resp.Data == nil || resp.Data.User == nil || resp.Data.User.Name == nil {
		log.Printf("names: contact API for %s: code=%d msg=%s", openID, resp.Code, resp.Msg)
		return openID
	}
	name := *resp.Data.User.Name
	r.set(openID, name)
	return name
}

// PreloadChat fetches all members of chatID via the IM API and caches their names.
// Idempotent — subsequent calls for the same chatID are no-ops.
// Requires only im:chat.member:readonly permission.
func (r *Resolver) PreloadChat(ctx context.Context, chatID string) {
	r.chatMu.Lock()
	if _, loaded := r.loadedChats[chatID]; loaded {
		r.chatMu.Unlock()
		return
	}
	r.loadedChats[chatID] = struct{}{}
	r.chatMu.Unlock()

	iter, err := r.client.Im.ChatMembers.GetByIterator(ctx,
		larkim.NewGetChatMembersReqBuilder().
			ChatId(chatID).
			MemberIdType("open_id").
			Build())
	if err != nil {
		log.Printf("names: load chat members %s: %v", chatID, err)
		return
	}
	count := 0
	for {
		ok, member, err := iter.Next()
		if err != nil {
			log.Printf("names: iterate chat members %s: %v", chatID, err)
			break
		}
		if !ok {
			break
		}
		if member.MemberId != nil && member.Name != nil && *member.Name != "" {
			r.set(*member.MemberId, *member.Name)
			count++
		}
	}
	log.Printf("names: cached %d members for chat %s", count, chatID)
}

// Seed pre-populates the cache from a stored (openID, name) pair.
// Skips entries where name is a fallback open_id (starts with "ou_" or equals openID).
// Does not overwrite an already-cached entry.
func (r *Resolver) Seed(openID, name string) {
	if openID == "" || name == "" || name == openID {
		return
	}
	if len(name) >= 3 && name[:3] == "ou_" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.cache[openID]; !exists {
		r.cache[openID] = name
	}
}

func (r *Resolver) get(id string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n, ok := r.cache[id]
	return n, ok
}

func (r *Resolver) set(id, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cache[id] = name
}
