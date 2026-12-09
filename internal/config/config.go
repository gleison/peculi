package config

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"time"
)

// Config can only be populated by Load. Its zero value is not valid for startup.
type Config struct {
	authority    string
	location     *time.Location
	databasePath DatabasePath
}

func (c Config) Authority() string          { return c.authority }
func (c Config) Location() *time.Location   { return c.location }
func (c Config) DatabasePath() DatabasePath { return c.databasePath }

// Errors identify variables, never their values, to avoid leaking configuration.
func Load(lookup func(string) (string, bool)) (Config, error) {
	host := "127.0.0.1"
	if value, ok := lookup("PECULI_HOST"); ok {
		host = value
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() || ip.Is4In6() || ip.Zone() != "" {
		return Config{}, fmt.Errorf("invalid PECULI_HOST")
	}
	port, ok := lookup("PECULI_PORT")
	variable := "PECULI_PORT"
	if !ok {
		port, ok = lookup("PORT")
		variable = "PORT"
	}
	if !ok {
		port = "3333"
	}
	if port == "" {
		return Config{}, fmt.Errorf("invalid %s", variable)
	}
	for _, digit := range port {
		if digit < '0' || digit > '9' {
			return Config{}, fmt.Errorf("invalid %s", variable)
		}
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return Config{}, fmt.Errorf("invalid %s", variable)
	}
	zone := "Local"
	if value, ok := lookup("PECULI_TIMEZONE"); ok {
		zone = value
	}
	if zone == "" {
		return Config{}, fmt.Errorf("invalid PECULI_TIMEZONE")
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return Config{}, fmt.Errorf("invalid PECULI_TIMEZONE")
	}
	database := "data/peculi.db"
	if value, ok := lookup("PECULI_DB_PATH"); ok {
		database = value
	}
	databasePath, err := ParseDatabasePath(database)
	if err != nil {
		return Config{}, err
	}
	return Config{authority: net.JoinHostPort(ip.String(), strconv.FormatUint(number, 10)), location: location, databasePath: databasePath}, nil
}
