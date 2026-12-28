package contracts

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

func Probe(rt http.RoundTripper, origin, key string) (string, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || origin != "https://"+u.Host || key == "" {
		return "", ErrAuth
	}
	c := Client{Transport: rt}
	var version struct{ Major, Minor, Patch int }
	var me struct{ ID string }
	if c.call("GET", origin+"/api/server/version", "", "Accept", "application/json", nil, &version) != nil || version.Major < 1 {
		return "", errors.New("Immich version unavailable, key was not sent")
	}
	if c.call("GET", origin+"/api/users/me", "", "x-api-key", key, nil, &me) != nil || !id.MatchString(me.ID) {
		return "", ErrAuth
	}
	return fmt.Sprintf("%d.%d.%d", version.Major, version.Minor, version.Patch), nil
}
