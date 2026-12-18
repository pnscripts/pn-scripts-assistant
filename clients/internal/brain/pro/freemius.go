package pro

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

/*
 * The Freemius licence API, the three calls a desktop program needs
 * (freemius.com/help/documentation/saas/integrating-license-key-activation,
 * read 13.12.2026):
 *
 *   POST /products/{product}/licenses/activate.json    {uid, license_key, title, version}
 *   GET  /products/{product}/installs/{install}/license.json?uid=&license_key=
 *   POST /products/{product}/licenses/deactivate.json  {uid, install_id, license_key}
 *
 * None takes an Authorization header. What Freemius answers is believed only
 * as far as it agrees with what was asked: the product, the plan, the install
 * and the key in the answer must be ours and the ones sent, or the answer is
 * refused as if Freemius had said no (WhyProduct).
 *
 * An answer that says nothing (no product, no plan) is a check that did not
 * get through, not a no: a broken answer must not end a paid licence.
 *
 * Errors come in two kinds, and the difference is the whole of the grace
 * rule: a Refusal is Freemius saying no (the key is unknown, cancelled,
 * expired, used up, not on this computer), which ends Pro now; anything else
 * (no network, a timeout, a 5xx, an answer that is not JSON) is a check that
 * did not get through, which Pro survives for GraceOffline.
 */

// Refusal is Freemius saying no.
type Refusal struct {
	Why     string // one of the Why reasons, or "used", "already", "refused"
	Code    string // Freemius's own error code, when it gave one
	Message string // Freemius's words, for the log
}

func (r *Refusal) Error() string {
	if r.Message != "" {
		return "Freemius refused: " + r.Message
	}

	return "Freemius refused: " + r.Why
}

// More reasons an activation can be refused for.
const (
	WhyUsed    = "used"    // the key is active on as many computers as it allows
	WhyAlready = "already" // the key is already active on this computer
	WhyRefused = "refused" // any other no
)

// IsRefusal is whether err is Freemius saying no.
func IsRefusal(err error) (*Refusal, bool) {
	var r *Refusal
	ok := errors.As(err, &r)

	return r, ok
}

// MostAnswer is the most of an answer read: a licence is a few hundred bytes.
const MostAnswer = 64 << 10

// Client speaks to the Freemius API.
type Client struct {
	// Base is the API address, API unless a test says.
	Base string

	// HTTP is the client used; one with a timeout when nil.
	HTTP *http.Client

	// Version is this program's version, sent with an activation.
	Version string
}

func (c *Client) base() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}

	return API
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}

	return &http.Client{Timeout: 20 * time.Second}
}

// Activation is what an activation gave.
type Activation struct {
	InstallID int64
	PlanID    int64
	PricingID int64
	PlanName  string
}

// Licence is what a check gave.
type Licence struct {
	ID        int64
	PlanID    int64
	PricingID int64
	Expires   *time.Time
	Test      bool

	// Date is the time on Freemius's clock when it answered (its Date
	// header), zero when it gave none: what a turned-back clock is told by.
	Date time.Time
}

// flexID is an id Freemius writes as a number or as a string of one.
type flexID int64

func (f *flexID) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0

		return nil
	}

	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf("not an id: %q", s)
	}

	*f = flexID(n)

	return nil
}

// Activate activates key on the computer known as uid, named title.
func (c *Client) Activate(ctx context.Context, uid, key, title string) (Activation, error) {
	body := map[string]any{"uid": uid, "license_key": key, "title": title}
	if c.Version != "" {
		body["version"] = c.Version
	}

	var got struct {
		PluginID  flexID `json:"plugin_id"`
		PlanID    flexID `json:"license_plan_id"`
		PricingID flexID `json:"license_pricing_id"`
		PlanName  string `json:"license_plan_name"`
		InstallID flexID `json:"install_id"`
	}

	if _, err := c.call(ctx, http.MethodPost, fmt.Sprintf("/products/%d/licenses/activate.json", ProductID), nil, body, &got); err != nil {
		return Activation{}, err
	}

	switch {
	case got.PluginID == 0 || got.PlanID == 0:
		return Activation{}, errors.New("Freemius answered an activation without its product or plan")
	case int64(got.PluginID) != ProductID:
		return Activation{}, &Refusal{Why: WhyProduct, Message: fmt.Sprintf("the key is for product %d, not this one", got.PluginID)}
	case len(Unlocks(int64(got.PlanID))) == 0:
		return Activation{}, &Refusal{Why: WhyProduct, Message: fmt.Sprintf("the key is for plan %d, which this program does not sell", got.PlanID)}
	case got.InstallID <= 0:
		return Activation{}, errors.New("Freemius answered an activation without an install")
	}

	return Activation{InstallID: int64(got.InstallID), PlanID: int64(got.PlanID), PricingID: int64(got.PricingID), PlanName: got.PlanName}, nil
}

// Check asks whether key is still active on install of the computer uid.
func (c *Client) Check(ctx context.Context, uid, key string, install int64) (Licence, error) {
	q := url.Values{}
	q.Set("uid", uid)
	q.Set("license_key", key)

	var got struct {
		ID          flexID  `json:"id"`
		PluginID    flexID  `json:"plugin_id"`
		PlanID      flexID  `json:"plan_id"`
		PricingID   flexID  `json:"pricing_id"`
		Expiration  *string `json:"expiration"`
		SecretKey   string  `json:"secret_key"`
		IsCancelled bool    `json:"is_cancelled"`
		Environment int     `json:"environment"`
	}

	header, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/products/%d/installs/%d/license.json", ProductID, install), q, nil, &got)
	if err != nil {
		return Licence{}, err
	}

	switch {
	case got.PluginID == 0 || got.PlanID == 0:
		return Licence{}, errors.New("Freemius answered a licence without its product or plan")
	case int64(got.PluginID) != ProductID:
		return Licence{}, &Refusal{Why: WhyProduct, Message: fmt.Sprintf("the licence is for product %d, not this one", got.PluginID)}
	case len(Unlocks(int64(got.PlanID))) == 0:
		return Licence{}, &Refusal{Why: WhyProduct, Message: fmt.Sprintf("the licence is for plan %d, which this program does not sell", got.PlanID)}
	case got.ID <= 0:
		return Licence{}, errors.New("Freemius answered a licence without an id")
	case subtle.ConstantTimeCompare([]byte(got.SecretKey), []byte(key)) != 1:
		return Licence{}, &Refusal{Why: WhyProduct, Message: "the licence answered is not the key that was asked about"}
	case got.IsCancelled:
		return Licence{}, &Refusal{Why: WhyCancelled, Message: "the licence was cancelled"}
	}

	l := Licence{ID: int64(got.ID), PlanID: int64(got.PlanID), PricingID: int64(got.PricingID), Test: got.Environment == 1}

	if d, err := http.ParseTime(header.Get("Date")); err == nil {
		l.Date = d.UTC()
	}

	if got.Expiration != nil && *got.Expiration != "" {
		t, err := time.ParseInLocation("2006-01-02 15:04:05", *got.Expiration, time.UTC)
		if err != nil {
			return Licence{}, fmt.Errorf("Freemius answered an end date that cannot be read: %q", *got.Expiration)
		}

		l.Expires = &t
	}

	return l, nil
}

// Deactivate frees this computer's place on the key.
func (c *Client) Deactivate(ctx context.Context, uid, key string, install int64) error {
	body := map[string]any{"uid": uid, "install_id": install, "license_key": key}

	var got map[string]any

	_, err := c.call(ctx, http.MethodPost, fmt.Sprintf("/products/%d/licenses/deactivate.json", ProductID), nil, body, &got)

	return err
}

// call makes one request and reads the answer into out.
func (c *Client) call(ctx context.Context, method, path string, q url.Values, body, out any) (http.Header, error) {
	where := c.base() + path
	if len(q) > 0 {
		where += "?" + q.Encode()
	}

	var reader io.Reader

	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}

		reader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, where, reader)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "PN-Scripts-Assistant/"+strings.TrimSpace(c.Version))

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.http().Do(req)
	if err != nil {
		// Said without the address: it carries the key in its query.
		return nil, fmt.Errorf("Freemius could not be reached: %w", unwrapURL(err))
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, MostAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("Freemius's answer could not be read: %w", err)
	}

	if len(raw) > MostAnswer {
		return nil, errors.New("Freemius's answer was too long to be a licence")
	}

	if res.StatusCode/100 != 2 {
		return nil, refusalOf(res.StatusCode, raw)
	}

	if err := json.Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("Freemius's answer could not be read: %w", err)
	}

	return res.Header, nil
}

// unwrapURL is the reason inside a *url.Error, without the address.
func unwrapURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}

	return err
}

/*
 * refusalOf is what a non-2xx answer means. Freemius's licence codes are a
 * no; a 404 on a check or a deactivation is "not active on this computer";
 * everything else (a 5xx, a 429, an answer without a code) is a check that
 * did not get through, and Pro survives it.
 *
 * Two codes are not in the reference but are what the live API answered on
 * 18.12.2026 (freemius_live_test.go): license_not_found (403) to a key it
 * does not know, and unauthorized_install_access (403) to an install that
 * is not this product's, which for an install it gave us means it is gone.
 */
func refusalOf(status int, raw []byte) error {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}

	_ = json.Unmarshal(raw, &body)

	code, message := body.Error.Code, body.Error.Message
	if len(message) > 300 {
		message = message[:300]
	}

	switch code {
	case "invalid_license_key", "license_not_found":
		return &Refusal{Why: WhyKey, Code: code, Message: message}
	case "unauthorized_install_access":
		return &Refusal{Why: WhyRemoved, Code: code, Message: message}
	case "license_expired":
		return &Refusal{Why: WhyExpired, Code: code, Message: message}
	case "license_utilized":
		return &Refusal{Why: WhyUsed, Code: code, Message: message}
	case "license_activated":
		return &Refusal{Why: WhyAlready, Code: code, Message: message}
	case "license_error":
		return &Refusal{Why: WhyRefused, Code: code, Message: message}
	}

	if status == http.StatusNotFound {
		return &Refusal{Why: WhyRemoved, Code: code, Message: message}
	}

	return fmt.Errorf("Freemius answered %d %s", status, code)
}
