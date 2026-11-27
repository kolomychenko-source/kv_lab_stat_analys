package auth

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

type LDAPConfig struct {
	Enabled      bool
	Host         string
	Port         int
	UseTLS       bool
	BaseDN       string
	BindDN       string
	BindPassword string
	UserFilter   string
}

func LDAPConfigFrom(m map[string]string) LDAPConfig {
	f := m["ldap_user_filter"]
	if f == "" {
		f = "(sAMAccountName=%s)"
	}
	return LDAPConfig{
		Enabled:      settings.Bool(m, "ldap_enabled"),
		Host:         m["ldap_host"],
		Port:         settings.Int(m, "ldap_port", 389),
		UseTLS:       settings.Bool(m, "ldap_use_tls"),
		BaseDN:       m["ldap_base_dn"],
		BindDN:       m["ldap_bind_dn"],
		BindPassword: m["ldap_bind_password"],
		UserFilter:   f,
	}
}

var (
	errLDAPUserNotFound  = errors.New("user not found or ambiguous")
	errLDAPEmptyPassword = errors.New("empty password")
)

type LDAPUserInfo struct {
	DN          string
	DisplayName string
	Email       string
}

func dial(c LDAPConfig) (*ldap.Conn, error) {
	if c.Host == "" {
		return nil, errors.New("не задан хост LDAP")
	}
	addr := net.JoinHostPort(c.Host, fmt.Sprint(c.Port))
	d := &net.Dialer{Timeout: 10 * time.Second}
	var conn *ldap.Conn
	var err error
	if c.UseTLS {
		conn, err = ldap.DialURL("ldaps://"+addr, ldap.DialWithDialer(d), ldap.DialWithTLSConfig(&tls.Config{ServerName: c.Host}))
	} else {
		conn, err = ldap.DialURL("ldap://"+addr, ldap.DialWithDialer(d))
	}
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(15 * time.Second)
	return conn, nil
}

func serviceBind(conn *ldap.Conn, c LDAPConfig) error {
	if c.BindDN == "" {
		return conn.UnauthenticatedBind("")
	}
	return conn.Bind(c.BindDN, c.BindPassword)
}

// LDAPTest проверяет соединение и привязку сервисной учётной записи.
func LDAPTest(c LDAPConfig) error {
	conn, err := dial(c)
	if err != nil {
		return fmt.Errorf("подключение: %w", err)
	}
	defer conn.Close()
	if err := serviceBind(conn, c); err != nil {
		return fmt.Errorf("привязка (bind): %w", err)
	}
	if c.BaseDN != "" {
		req := ldap.NewSearchRequest(c.BaseDN, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 10, false, "(objectClass=*)", []string{"dn"}, nil)
		if _, err := conn.Search(req); err != nil {
			return fmt.Errorf("поиск в Base DN: %w", err)
		}
	}
	return nil
}

// LDAPAuthenticate: bind сервисной учёткой → поиск пользователя → bind пользователем.
func LDAPAuthenticate(c LDAPConfig, username, password string) (*LDAPUserInfo, error) {
	if password == "" {
		return nil, errLDAPEmptyPassword
	}
	conn, err := dial(c)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := serviceBind(conn, c); err != nil {
		return nil, err
	}
	filter := fmt.Sprintf(c.UserFilter, ldap.EscapeFilter(username))
	req := ldap.NewSearchRequest(c.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, 15, false, filter,
		[]string{"dn", "displayName", "cn", "mail"}, nil)
	res, err := conn.Search(req)
	if err != nil {
		return nil, err
	}
	if len(res.Entries) != 1 {
		return nil, errLDAPUserNotFound
	}
	e := res.Entries[0]
	if err := conn.Bind(e.DN, password); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return nil, fmt.Errorf("%w: %v", errLDAPUserNotFound, err)
		}
		return nil, err
	}
	name := e.GetAttributeValue("displayName")
	if name == "" {
		name = e.GetAttributeValue("cn")
	}
	return &LDAPUserInfo{DN: e.DN, DisplayName: name, Email: e.GetAttributeValue("mail")}, nil
}
