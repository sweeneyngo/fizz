// Package localimmich provisions only an isolated loopback test instance.
package localimmich

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"os"
	"path/filepath"
)

const URL = contracts.LocalURL

type User struct {
	Email, Password, ID, Key string
	Tags                     map[Label]string
}
type Config struct {
	Users map[string]*User
	Album string
}
type Store struct {
	path  string
	vault contracts.Vault
}

func Open(dir, keyFile string, create bool) (Store, *Config, error) {
	var db Store
	path := filepath.Join(dir, "immich.enc")
	if create {
		if _, e := os.Stat(keyFile); os.IsNotExist(e) {
			f, e := os.OpenFile(keyFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return db, nil, e
			}
			b := make([]byte, 32)
			rand.Read(b)
			_, e = f.Write(b)
			if f.Close() != nil || e != nil {
				return db, nil, errors.New("cannot store server key")
			}
		}
	}
	info, e := os.Stat(keyFile)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return db, nil, errors.New("private server key required")
	}
	key, e := os.ReadFile(keyFile)
	if e != nil {
		return db, nil, e
	}
	v, e := contracts.NewVault(key)
	if e != nil {
		return db, nil, e
	}
	db = Store{path, v}
	data, e := os.ReadFile(path)
	if create && os.IsNotExist(e) {
		c := &Config{Users: map[string]*User{}}
		for _, name := range []string{"admin", "member"} {
			c.Users[name] = &User{Email: "fizz-" + name + "@example.com", Password: rand.Text() + "aA1!"}
		}
		return db, c, db.Save(c)
	}
	if e != nil {
		return db, nil, e
	}
	t, e := v.Open("fizz-local", URL, data)
	if e != nil {
		return db, nil, e
	}
	var c Config
	if json.Unmarshal([]byte(t.Access), &c) != nil || c.Users["admin"] == nil || c.Users["member"] == nil {
		return db, nil, errors.New("invalid local configuration")
	}
	return db, &c, nil
}
func (s Store) Save(c *Config) error {
	b, e := json.Marshal(c)
	if e != nil {
		return e
	}
	data := s.vault.Seal("fizz-local", URL, contracts.Tokens{Access: string(b)})
	f, e := os.CreateTemp(filepath.Dir(s.path), "config-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	if f.Close() != nil || e != nil {
		return errors.New("config write failed")
	}
	return os.Rename(f.Name(), s.path)
}
