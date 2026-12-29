package mail

import (
	"errors"
	"fmt"

	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/oauth"
)

// oauthFields are the fields of auth oauth2, the same in smtp and imap connections.
type oauthFields struct {
	User, Tenant, ClientID, ClientSecret, Scope, TokenURL string
}

// clientCredentials checks the fields of auth oauth2 (S62b); mailbox explains user. The
// token is a credential like a password and never travels unencrypted, except to the own
// computer.
func clientCredentials(f oauthFields, mailbox string, unencrypted bool) (*oauth.ClientCredentials, error) {
	missing := func(field string) error { return fmt.Errorf("auth oauth2 needs %s", field) }
	switch {
	case f.User == "":
		return nil, missing("user (" + mailbox + ")")
	case f.ClientID == "":
		return nil, missing("clientId")
	case f.ClientSecret == "":
		return nil, missing("clientSecret")
	case f.Tenant == "" && f.TokenURL == "":
		return nil, missing("tenant or tokenUrl")
	case unencrypted:
		return nil, errors.New("the token would be sent unencrypted; use tls: starttls or tls")
	}
	cc := &oauth.ClientCredentials{TokenURL: f.TokenURL, ClientID: f.ClientID, ClientSecret: f.ClientSecret, Scope: f.Scope}
	if cc.TokenURL == "" {
		cc.TokenURL = oauth.MicrosoftTokenURL(f.Tenant)
	}
	if cc.Scope == "" {
		cc.Scope = connections.DefaultMailScope
	}
	if err := oauth.CheckURL(cc.TokenURL); err != nil {
		return nil, err
	}
	return cc, nil
}
