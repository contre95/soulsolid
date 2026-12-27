package auth

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/hosting/respond"
	"github.com/gofiber/fiber/v3"
)

const (
	dateLayout = "2006-01-02"
	// defaultTokenDays is the expiry preselected for a new token.
	defaultTokenDays = 90
)

type scopeOption struct {
	Value       string
	Description string
	Checked     bool
}

// tokenFields is the part of the create and edit forms they share.
type tokenFields struct {
	Scopes  []scopeOption
	Expires string // date input value
	Never   bool
}

func newTokenFields(checked []string, expires string, never bool) tokenFields {
	f := tokenFields{Expires: expires, Never: never}
	for _, info := range access.Catalog() {
		f.Scopes = append(f.Scopes, scopeOption{
			Value:       string(info.Scope),
			Description: info.Description,
			Checked:     slices.Contains(checked, string(info.Scope)),
		})
	}
	return f
}

type tokenView struct {
	ID, Name, Masked, Scopes, Created, Expires, LastUsed string
	Expired                                              bool
	Form                                                 tokenFields
}

func formatDay(unix int64) string {
	if unix == 0 {
		return "never"
	}
	return time.Unix(unix, 0).Format(dateLayout)
}

func defaultExpiry() string {
	return time.Now().AddDate(0, 0, defaultTokenDays).Format(dateLayout)
}

func toView(t *APIToken) tokenView {
	scopes := strings.Fields(t.Scopes.String())
	expires := defaultExpiry()
	if t.Expires != 0 {
		expires = formatDay(t.Expires)
	}
	return tokenView{
		ID:       t.ID,
		Name:     t.Name,
		Masked:   t.MaskedToken(),
		Scopes:   strings.Join(scopes, ", "),
		Created:  formatDay(t.Created),
		Expires:  formatDay(t.Expires),
		LastUsed: formatDay(t.LastUsed),
		Expired:  t.Expires != 0 && t.Expires <= time.Now().Unix(),
		Form:     newTokenFields(scopes, expires, t.Expires == 0),
	}
}

type tokenForm struct {
	Name    string   `form:"name"`
	Scopes  []string `form:"scopes"`
	Expires string   `form:"expires"`
	Never   bool     `form:"never"`
}

// request converts the form. A token lasts through the end of the chosen day.
func (f tokenForm) request() (TokenRequest, error) {
	req := TokenRequest{Name: f.Name, Scopes: f.Scopes}
	if f.Never {
		return req, nil
	}
	day, err := time.ParseInLocation(dateLayout, f.Expires, time.Local)
	if err != nil {
		return req, TokenErrors{"expires": "Pick an expiry date or select never expires"}
	}
	req.Expires = day.AddDate(0, 0, 1).Add(-time.Second)
	return req, nil
}

// renderTokens renders the tokens page, with newToken shown once when set.
func (s *Service) renderTokens(c fiber.Ctx, newToken string) error {
	tokens, err := s.ListAPITokens(c.Context(), UserID(c))
	if err != nil {
		return err
	}
	views := make([]tokenView, len(tokens))
	for i, t := range tokens {
		views[i] = toView(t)
	}
	data := fiber.Map{
		"Title":      "API Tokens",
		"Tokens":     views,
		"Form":       newTokenFields(nil, defaultExpiry(), false),
		"NewToken":   newToken,
		"MCPEnabled": s.cfg.Get().MCP.Enabled,
	}
	return respond.Section(c, "tokens", data)
}

func (s *Service) listTokens(c fiber.Ctx) error {
	return s.renderTokens(c, "")
}

// formErr shows what was wrong with a submitted form as a toast, leaving the
// form as the user filled it.
func formErr(c fiber.Ctx, err error) error {
	var invalid TokenErrors
	if errors.As(err, &invalid) {
		var msgs []string
		for _, msg := range invalid {
			msgs = append(msgs, msg)
		}
		slices.Sort(msgs)
		c.Set("HX-Retarget", "#toast-container")
		c.Set("HX-Reswap", "beforeend")
		return respond.ToastErr(c, fiber.StatusBadRequest, strings.Join(msgs, ". "))
	}
	if errors.Is(err, ErrInvalidAPIToken) {
		return respond.ToastErr(c, fiber.StatusNotFound, "Token not found")
	}
	return err
}

func (s *Service) createToken(c fiber.Ctx) error {
	var form tokenForm
	if err := c.Bind().Form(&form); err != nil {
		return respond.BindErr(c, err)
	}
	req, err := form.request()
	if err != nil {
		return formErr(c, err)
	}
	raw, err := s.CreateAPIToken(c.Context(), UserID(c), req)
	if err != nil {
		return formErr(c, err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return s.renderTokens(c, raw)
}

func (s *Service) updateToken(c fiber.Ctx) error {
	var form tokenForm
	if err := c.Bind().Form(&form); err != nil {
		return respond.BindErr(c, err)
	}
	req, err := form.request()
	if err != nil {
		return formErr(c, err)
	}
	if err := s.UpdateAPIToken(c.Context(), UserID(c), c.Params("id"), req); err != nil {
		return formErr(c, err)
	}
	return s.renderTokens(c, "")
}

func (s *Service) revokeToken(c fiber.Ctx) error {
	if err := s.RevokeAPIToken(c.Context(), c.Params("id"), UserID(c)); err != nil {
		return err
	}
	return s.renderTokens(c, "")
}
