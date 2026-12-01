// Package cred loads OSS credentials the way ossfs 1.x does: a passwd file with
// "bucket:access-key-id:access-key-secret[:session-token]" lines, or the
// OSS_ACCESS_KEY_ID / OSS_ACCESS_KEY_SECRET environment variables.
package cred

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// Env variable names understood by ossfs.
const (
	EnvAccessKeyID     = "OSS_ACCESS_KEY_ID"
	EnvAccessKeySecret = "OSS_ACCESS_KEY_SECRET"
	EnvSessionToken    = "OSS_SESSION_TOKEN"
)

// Credentials holds one set of OSS credentials.
type Credentials struct {
	AccessKeyID     string
	AccessKeySecret string
	SecurityToken   string
}

// FromEnv returns credentials from the environment, or nil when unset.
func FromEnv() *Credentials {
	ak := os.Getenv(EnvAccessKeyID)
	sk := os.Getenv(EnvAccessKeySecret)
	if ak == "" || sk == "" {
		return nil
	}
	return &Credentials{AccessKeyID: ak, AccessKeySecret: sk, SecurityToken: os.Getenv(EnvSessionToken)}
}

// Load returns credentials for bucket. Resolution order:
//  1. environment variables
//  2. passwdFile (an explicit -o passwd_file=...)
//  3. ${HOME}/.passwd-ossfs and /etc/passwd-ossfs
func Load(bucket, passwdFile string) (*Credentials, error) {
	if c := FromEnv(); c != nil {
		return c, nil
	}
	candidates := []string{}
	if passwdFile != "" {
		candidates = append(candidates, passwdFile)
	} else {
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, home+"/.passwd-ossfs")
		}
		candidates = append(candidates, "/etc/passwd-ossfs")
	}
	var lastErr error
	for _, f := range candidates {
		c, err := loadFromFile(f, bucket)
		if err == nil {
			return c, nil
		}
		lastErr = err
		if !os.IsNotExist(err) {
			return nil, err
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no OSS credentials: set %s/%s or create ~/.passwd-ossfs", EnvAccessKeyID, EnvAccessKeySecret)
}

// loadFromFile parses one passwd file.
func loadFromFile(file, bucket string) (*Credentials, error) {
	st, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if err := checkPerm(file, st.Mode()); err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Split(text, ":")
		if len(fields) < 3 {
			return nil, fmt.Errorf("%s:%d: expected bucket:access-key-id:access-key-secret[:token]", file, line)
		}
		if fields[0] != bucket {
			continue
		}
		c := &Credentials{AccessKeyID: fields[1], AccessKeySecret: fields[2]}
		if len(fields) >= 4 {
			c.SecurityToken = fields[3]
		}
		return c, nil
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%s: no credentials for bucket %q", file, bucket)
}

// checkPerm enforces ossfs' file permission rules: the file must not be
// readable or writable by others, and 0640 is only tolerated when it is not
// world readable.
func checkPerm(file string, mode os.FileMode) error {
	perm := mode.Perm()
	if perm&0007 != 0 {
		return fmt.Errorf("%s has mode %04o: must not be accessible by others (chmod 600)", file, perm)
	}
	if perm&0020 != 0 {
		return fmt.Errorf("%s has mode %04o: group must not have write permission (chmod 640 or 600)", file, perm)
	}
	return nil
}
