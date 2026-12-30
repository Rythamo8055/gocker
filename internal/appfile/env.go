package appfile

import "github.com/goccy/go-yaml"

// EnvOnly returns the part of a file that counts for the other processes of an app too: its variables. How they are
// started and where they store data is theirs.
func EnvOnly(text string) (string, error) {
	f, err := Parse(text)
	if err != nil || len(f.Env) == 0 {
		return "", err
	}
	raw, err := yaml.Marshal(File{Env: f.Env})
	return string(raw), err
}
