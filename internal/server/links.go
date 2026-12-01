package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-garage/internal/store"
)

// Pocket Core app links (docs/links.md in pocket-homelab-core): another
// Pocket app may act here for a person with a pcx_ token, only within these
// scopes. A link sees exactly what the person sees with their own login (the
// vehicles they own or are a member of); every route not listed in linkRoutes
// stays closed to it, and so does the LubeLogger-compatible /api/* surface.

var linkOffers = []core.Offer{
	{Scope: "vehicles:read", Name: "See your vehicles and their costs", Description: "List your vehicles, fill-ups, service records, tyres, reminders and papers with their end dates, for your journal and Pocket Renewals."},
	{Scope: "vehicles:write", Name: "Log fill-ups, service and reminders", Description: "Log fill-ups, service/repair/expense records, odometer readings, notes and reminders, and mark reminders done."},
}

// portable is what Pocket Move may copy out and bring in for a person
// (docs/move.md in pocket-homelab-core); Register adds move:export/import.
var portable = &core.Portable{
	Exports: []core.PortableExport{
		{Path: "/api/v1/export.json", File: "garage.json", Kind: core.KindPocket, Title: "Every vehicle you own with its service records, fill-ups, odometer readings, reminders, plans and notes"},
	},
	Imports: []core.PortableImport{
		{Path: "/api/v1/import", Kind: core.KindPocket, ContentType: "application/json", MaxBytes: 64 << 20, Title: "Adds the vehicles from another box with everything in them; a vehicle you already have is left alone"},
	},
}

// capabilities is what Pocket Search, Pocket Day and Pocket Hub may ask
// (docs/capabilities.md in pocket-homelab-core): one fixed route each, read
// as the person, only what that person sees (capabilities.go). No quick
// capture: a fill-up needs its odometer, volume and cost.
var capabilities = core.Capabilities{
	Search: &core.Searchable{What: "Your vehicles, service records, fill-ups and reminders", Kinds: []string{"vehicle", "record", "fill-up", "reminder"}, Bangs: []string{"garage", "car"}},
	Day:    &core.DayFeed{Label: "Garage", One: "entry", Many: "entries", Unit: "amount", What: "The fill-ups, service and other costs you logged that day, and the reminders due"},
	Widget: &core.Widget{Title: "Garage", What: "Reminders that are due or coming up, then each vehicle's odometer and last fill-up"},
}

type linkRoute struct {
	methods string
	path    *regexp.Regexp
	scope   string // "" = any linked app
}

var linkRoutes = []linkRoute{
	{"GET", regexp.MustCompile(`^/api/v1/auth/me$`), ""},
	{"GET", regexp.MustCompile(`^/api/v1/vehicles$`), "vehicles:read"},
	{"GET", regexp.MustCompile(`^/api/v1/vehicles/\d+$`), "vehicles:read"},
	{"GET", regexp.MustCompile(`^/api/v1/vehicles/\d+/fuel$`), "vehicles:read"},
	{"GET", regexp.MustCompile(`^/api/v1/vehicles/\d+/records$`), "vehicles:read"},
	// dated reminders and papers with an end date (Pocket Renewals tracks registration, inspection, insurance)
	{"GET", regexp.MustCompile(`^/api/v1/reminders$`), "vehicles:read"},
	{"GET", regexp.MustCompile(`^/api/v1/vehicles/\d+/(reminders|documents|tyres|hygiene)$`), "vehicles:read"},
	// vehicles:write — log fill-ups, service records, odometer readings, notes, reminders and tyre mounts
	{"POST", regexp.MustCompile(`^/api/v1/vehicles/\d+/(fuel|records|odometer|reminders|notes)$`), "vehicles:write"},
	{"POST", regexp.MustCompile(`^/api/v1/vehicles/\d+/reminders/\d+/done$`), "vehicles:write"},
	{"POST", regexp.MustCompile(`^/api/v1/vehicles/\d+/tyres/\d+/mount$`), "vehicles:write"},
}

var errLinkScope = errors.New("outside the link's scope")

func linkAllows(scopes []string, r *http.Request) bool {
	if portable.LinkAllows(scopes, r) || changeFeed.LinkAllows(scopes, r) || capabilities.LinkAllows(scopes, r) {
		return true
	}
	for _, lr := range linkRoutes {
		if !strings.Contains(" "+lr.methods+" ", " "+r.Method+" ") || !lr.path.MatchString(r.URL.Path) {
			continue
		}
		if lr.scope == "" {
			return true
		}
		for _, sc := range scopes {
			if sc == lr.scope {
				return true
			}
		}
	}
	return false
}

// linkUser validates a pcx_ token and maps it to the person it acts for.
func (s *Server) linkUser(ctx context.Context, tok string, r *http.Request) (*store.User, error) {
	in, err := s.core.Introspect(ctx, tok)
	if err != nil {
		return nil, err
	}
	if !in.Active || !in.Delegated() || in.User == nil || in.User.Email == "" || in.App == nil || in.App.Slug == "" {
		return nil, http.ErrNoCookie
	}
	if !linkAllows(strings.Fields(in.Scope), r) {
		return nil, errLinkScope
	}
	return s.coreIdentityUser(ctx, in)
}
