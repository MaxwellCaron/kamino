package activedirectory

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"unicode/utf16"

	"github.com/go-ldap/ldap/v3"
)

func encodePassword(password string) []byte {
	quoted := "\"" + password + "\""
	encoded := utf16.Encode([]rune(quoted))
	buf := make([]byte, len(encoded)*2)
	for i, v := range encoded {
		binary.LittleEndian.PutUint16(buf[i*2:], v)
	}
	return buf
}

func (c *Client) CreateUser(ctx context.Context, username, password, description string) (User, error) {
	conn, err := c.connect(ctx)
	if err != nil {
		return User{}, err
	}
	defer conn.Close()

	dn := fmt.Sprintf("CN=%s,%s", ldap.EscapeDN(username), c.userOU)

	addReq := ldap.NewAddRequest(dn, nil)
	addReq.Attribute("objectClass", []string{"top", "person", "organizationalPerson", "user"})
	addReq.Attribute("sAMAccountName", []string{username})
	addReq.Attribute("userPrincipalName", []string{username + "@" + c.domainFromBaseDN()})
	addReq.Attribute("unicodePwd", []string{string(encodePassword(password))})
	// 512 = NORMAL_ACCOUNT (enabled)
	addReq.Attribute("userAccountControl", []string{"512"})
	if description != "" {
		addReq.Attribute("description", []string{description})
	}

	if err := conn.Add(addReq); err != nil {
		return User{}, fmt.Errorf("ldap create user: %w", err)
	}

	user, err := c.fetchUserByDN(conn, dn)
	if err != nil {
		return User{}, err
	}
	if user == nil {
		return User{}, fmt.Errorf("ldap create user: created user %q could not be reloaded", username)
	}

	return *user, nil
}

// UpdateUser modifies the logon name and profile metadata of an existing user.
func (c *Client) UpdateUser(ctx context.Context, dn, username, fullName, description string) error {
	conn, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	modReq := ldap.NewModifyRequest(dn, nil)
	modReq.Replace("sAMAccountName", []string{username})
	modReq.Replace("userPrincipalName", []string{username + "@" + c.domainFromBaseDN()})
	if fullName != "" {
		modReq.Replace("displayName", []string{fullName})
	} else {
		modReq.Replace("displayName", nil)
	}
	if description != "" {
		modReq.Replace("description", []string{description})
	} else {
		modReq.Replace("description", nil)
	}

	if err := conn.Modify(modReq); err != nil {
		return fmt.Errorf("ldap update user: %w", err)
	}
	return nil
}

func (c *Client) SetPassword(ctx context.Context, dn, password string) error {
	conn, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	modReq := ldap.NewModifyRequest(dn, nil)
	modReq.Replace("unicodePwd", []string{string(encodePassword(password))})

	if err := conn.Modify(modReq); err != nil {
		return fmt.Errorf("ldap set password: %w", err)
	}
	return nil
}

func (c *Client) SetUserEnabled(ctx context.Context, dn string, enabled bool) error {
	conn, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	result, err := conn.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject,
		ldap.NeverDerefAliases, 1, 0, false, "(objectClass=user)", []string{"userAccountControl"}, nil))
	if err != nil {
		return err
	}
	if len(result.Entries) != 1 {
		return fmt.Errorf("AD user no longer exists")
	}
	flags, err := strconv.Atoi(result.Entries[0].GetAttributeValue("userAccountControl"))
	if err != nil {
		return fmt.Errorf("invalid userAccountControl: %w", err)
	}
	const accountDisable = 2
	updated := flags | accountDisable
	if enabled {
		updated = flags &^ accountDisable
	}
	if updated == flags {
		return nil
	}
	req := ldap.NewModifyRequest(dn, nil)
	req.Replace("userAccountControl", []string{strconv.Itoa(updated)})
	return conn.Modify(req)
}

func (c *Client) DeleteUser(ctx context.Context, dn string) error {
	conn, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if err := conn.Del(ldap.NewDelRequest(dn, nil)); err != nil {
		return fmt.Errorf("ldap delete user: %w", err)
	}
	return nil
}
