// Package bfapi is a small client for the Betfair Exchange API: log in, keep
// the session alive, and read markets. It only reads; it never places bets.
//
// Every request carries two headers: X-Application (your app key) and
// X-Authentication (the session token from logging in). Requests and replies
// are JSON-RPC: {"jsonrpc":"2.0","method":"SportsAPING/v1.0/<name>",...}.
//
// The session token is a secret, like a password: this package never prints
// or saves it.
package bfapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The addresses Betfair Australia's guides give. They can be changed for tests.
const (
	LoginURL = "https://identitysso.betfair.com.au/api/"
	APIURL   = "https://api.betfair.com/exchange/betting/json-rpc/v1"
)

// Client talks to Betfair. Make one with New.
type Client struct {
	AppKey   string
	Username string
	Password string
	LoginURL string // ends in /api/
	APIURL   string
	HTTP     *http.Client

	token string
}

// New makes a client with Betfair's real addresses.
func New(appKey, username, password string) *Client {
	return &Client{
		AppKey: appKey, Username: username, Password: password,
		LoginURL: LoginURL, APIURL: APIURL,
		HTTP: &http.Client{Timeout: 30 * time.Second},
	}
}

// ErrSession means the session expired or was never started: log in again.
var ErrSession = errors.New("betfair session expired or missing")

// APIError is an error Betfair returned, such as TOO_MUCH_DATA.
type APIError struct{ Code, Message string }

func (e *APIError) Error() string { return "betfair: " + e.Code + " " + e.Message }

type ssoReply struct {
	Token  string `json:"token"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

// Login starts a session with the username and password ("interactive
// login"). It tries once: a program that keeps retrying a bad password can
// get the account locked.
func (c *Client) Login() error {
	form := url.Values{"username": {c.Username}, "password": {c.Password}}
	var r ssoReply
	if err := c.sso("login", strings.NewReader(form.Encode()), &r); err != nil {
		return err
	}
	if r.Status != "SUCCESS" || r.Token == "" {
		return fmt.Errorf("betfair login failed: %s %s%s", r.Status, r.Error, loginHint(r.Error))
	}
	c.token = r.Token
	return nil
}

func loginHint(code string) string {
	switch code {
	case "INVALID_USERNAME_OR_PASSWORD":
		return " (check BF_USERNAME and BF_PASSWORD)"
	case "BETTING_RESTRICTED_LOCATION":
		return " (Betfair only allows logins from Australia, NZ, the UK, Ireland and Finland)"
	case "INVALID_APP_KEY", "NO_APP_KEY":
		return " (check BF_APP_KEY)"
	case "TEMPORARY_BAN_TOO_MANY_REQUESTS":
		return " (wait 20 minutes before trying again)"
	}
	return ""
}

// KeepAlive extends the session. Australian sessions last 12 hours.
func (c *Client) KeepAlive() error {
	if c.token == "" {
		return ErrSession
	}
	var r ssoReply
	if err := c.sso("keepAlive", nil, &r); err != nil {
		return err
	}
	if r.Status != "SUCCESS" {
		return fmt.Errorf("%w: keepAlive %s %s", ErrSession, r.Status, r.Error)
	}
	return nil
}

func (c *Client) sso(path string, body io.Reader, out *ssoReply) error {
	req, err := http.NewRequest("POST", c.LoginURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Application", c.AppKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if c.token != "" {
		req.Header.Set("X-Authentication", c.token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("betfair %s: HTTP %d, reply not understood", path, resp.StatusCode)
	}
	return nil
}

// Call runs one API method, e.g. "listMarketCatalogue", and decodes the
// result into out.
func (c *Client) Call(method string, params, out any) error {
	if c.token == "" {
		return ErrSession
	}
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "method": "SportsAPING/v1.0/" + method, "params": params, "id": 1,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", c.APIURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("X-Application", c.AppKey)
	req.Header.Set("X-Authentication", c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	var reply struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    struct {
				APINGException struct {
					ErrorCode    string `json:"errorCode"`
					ErrorDetails string `json:"errorDetails"`
				} `json:"APINGException"`
			} `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return fmt.Errorf("betfair %s: HTTP %d, reply not understood", method, resp.StatusCode)
	}
	if reply.Error != nil {
		code := reply.Error.Data.APINGException.ErrorCode
		if code == "" {
			code = reply.Error.Message
		}
		if code == "INVALID_SESSION_INFORMATION" || code == "NO_SESSION" {
			return ErrSession
		}
		return &APIError{Code: code, Message: reply.Error.Data.APINGException.ErrorDetails}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(reply.Result, out)
}
