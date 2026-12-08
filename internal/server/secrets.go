package server

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/secrets"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// The API reports the state of a stored secret instead of its value.
const (
	secretSet        = "set"
	secretUnreadable = "unreadable"
)

// monitorView is a monitor plus the state of the secrets that live outside its
// configuration document.
type monitorView struct {
	model.Monitor
	Secrets map[string]string `json:"secrets,omitempty"`
}

// channelView is the channel counterpart of monitorView.
type channelView struct {
	model.NotificationChannel
	Secrets map[string]string `json:"secrets,omitempty"`
}

// secretWrite is what a submitted document asks for on the secret paths.
type secretWrite struct {
	set   map[string]string
	clear []string
	keep  []string
}

// secretPaths returns the dotted paths the plugin marks as secret.
func (s *Server) secretPaths(ctx context.Context, pluginID string) []string {
	if pluginID == "" || s.deps.Plugins == nil {
		return nil
	}
	detail, err := s.deps.Plugins.Get(ctx, pluginID)
	if err != nil {
		return nil
	}
	return manifest.SecretPaths(detail.ConfigSchema)
}

// splitSecrets takes the secret paths out of a submitted document: an absent
// or empty value keeps what is stored, null clears it and a string replaces it.
func splitSecrets(config json.RawMessage, paths []string) (json.RawMessage, secretWrite, error) {
	write := secretWrite{set: map[string]string{}}
	if len(paths) == 0 {
		return config, write, nil
	}
	doc := map[string]any{}
	if len(config) > 0 {
		if err := json.Unmarshal(config, &doc); err != nil {
			return nil, write, fmt.Errorf("config must be a JSON object")
		}
	}

	public, found := manifest.TakePaths(doc, paths)
	for _, path := range paths {
		value, present := found[path]
		if !present {
			write.keep = append(write.keep, path)
			continue
		}
		switch typed := value.(type) {
		case nil:
			write.clear = append(write.clear, path)
		case string:
			if typed == "" {
				write.keep = append(write.keep, path)
				continue
			}
			write.set[path] = typed
		default:
			return nil, write, fmt.Errorf("secret %q must be a string or null", path)
		}
	}

	encoded, err := json.Marshal(public)
	if err != nil {
		return nil, write, fmt.Errorf("encode config: %w", err)
	}
	return encoded, write, nil
}

// storedSecrets decrypts what is on disk for one owner. A ciphertext the
// current key cannot open is reported as unreadable rather than as an error,
// so a key change degrades to "enter the secret again" instead of a 500.
func (s *Server) storedSecrets(ctx context.Context, ownerType string, ownerID int64) (map[string]string, map[string]struct{}, error) {
	stored, err := s.deps.Store.ListConfigSecrets(ctx, ownerType, ownerID)
	if err != nil {
		return nil, nil, err
	}
	values := make(map[string]string, len(stored))
	unreadable := map[string]struct{}{}
	for _, secret := range stored {
		if s.deps.Cipher == nil {
			unreadable[secret.Key] = struct{}{}
			continue
		}
		plaintext, err := s.deps.Cipher.Decrypt(secret.Ciphertext, secrets.AAD(ownerType, ownerID, secret.Key))
		if err != nil {
			unreadable[secret.Key] = struct{}{}
			continue
		}
		values[secret.Key] = plaintext
	}
	return values, unreadable, nil
}

// secretStates reports, per path, whether a stored secret can be read.
func (s *Server) secretStates(ctx context.Context, ownerType string, ownerID int64) map[string]string {
	values, unreadable, err := s.storedSecrets(ctx, ownerType, ownerID)
	if err != nil || (len(values) == 0 && len(unreadable) == 0) {
		return nil
	}
	states := make(map[string]string, len(values)+len(unreadable))
	for path := range values {
		states[path] = secretSet
	}
	for path := range unreadable {
		states[path] = secretUnreadable
	}
	return states
}

// fullConfig rebuilds the document a plugin would receive, so schema
// validation sees the secrets that stay as well as the ones being replaced.
func (s *Server) fullConfig(ctx context.Context, ownerType string, ownerID int64, public json.RawMessage, write secretWrite) (json.RawMessage, error) {
	if len(write.set) == 0 && len(write.keep) == 0 {
		return public, nil
	}
	values, unreadable, err := s.storedSecrets(ctx, ownerType, ownerID)
	if err != nil {
		return nil, err
	}

	merged := make(map[string]string, len(write.set)+len(write.keep))
	for path, value := range write.set {
		merged[path] = value
	}
	for _, path := range write.keep {
		if _, bad := unreadable[path]; bad {
			return nil, fmt.Errorf("secret %q cannot be read with the current key; enter it again", path)
		}
		if value, ok := values[path]; ok {
			merged[path] = value
		}
	}

	doc := map[string]any{}
	if len(public) > 0 {
		if err := json.Unmarshal(public, &doc); err != nil {
			return nil, fmt.Errorf("config must be a JSON object")
		}
	}
	encoded, err := json.Marshal(manifest.MergeSecrets(doc, merged))
	if err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	return encoded, nil
}

// applySecrets persists the submitted secret changes.
func (s *Server) applySecrets(ctx context.Context, ownerType string, ownerID int64, write secretWrite) error {
	if len(write.set) == 0 && len(write.clear) == 0 {
		return nil
	}
	if s.deps.Cipher == nil {
		return fmt.Errorf("secrets are not available in this build")
	}
	sealed := make(map[string]string, len(write.set))
	for path, value := range write.set {
		ciphertext, err := s.deps.Cipher.Encrypt(value, secrets.AAD(ownerType, ownerID, path))
		if err != nil {
			return err
		}
		sealed[path] = ciphertext
	}
	return s.deps.Store.ApplyConfigSecrets(ctx, ownerType, ownerID, sealed, write.clear)
}

func (s *Server) monitorView(ctx context.Context, m model.Monitor) monitorView {
	return monitorView{Monitor: m, Secrets: s.secretStates(ctx, store.SecretOwnerMonitor, m.ID)}
}

func (s *Server) channelView(ctx context.Context, ch model.NotificationChannel) channelView {
	return channelView{NotificationChannel: ch, Secrets: s.secretStates(ctx, store.SecretOwnerChannel, ch.ID)}
}
