package config

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// pluginSecretFileName holds dotted plugin setting keys recorded from a
// plugin descriptor. It stores names, never values, so a later config read
// can mask them without launching the plugin again.
const pluginSecretFileName = "plugin-secret-keys.json"

// PluginSettingNote is one advertised plugin setting. Key is the setting
// name, such as "region", not the dotted config path.
type PluginSettingNote struct {
	Key    string
	Secret bool
}

type pluginSettingCatalogFile struct {
	Known  []string `json:"known"`
	Secret []string `json:"secret"`
}

var (
	pluginSecretMu   sync.Mutex          //nolint:gochecknoglobals // remembered plugin setting names
	pluginSecretKeys = map[string]bool{} //nolint:gochecknoglobals // dotted keys a plugin marked secret
	pluginKnownKeys  = map[string]bool{} //nolint:gochecknoglobals // dotted keys a plugin has advertised
	pluginDirty      = map[string]bool{} //nolint:gochecknoglobals // plugins whose catalog must be written
	pluginSecretLoad sync.Once           //nolint:gochecknoglobals // loads the key-name file once
)

// NotePluginCatalog replaces the recorded settings for one plugin with notes
// from a descriptor list. An empty list means the plugin advertised none, so
// previously recorded keys for it become unknown again. It reports whether
// the record changed.
func NotePluginCatalog(plugin string, notes []PluginSettingNote) bool {
	if plugin == "" {
		return false
	}
	prefix := keyPluginsPrefix + plugin + "."
	loadPluginSecretKeys()
	pluginSecretMu.Lock()
	defer pluginSecretMu.Unlock()
	beforeKnown := prefixSnapshot(pluginKnownKeys, prefix)
	beforeSecret := prefixSnapshot(pluginSecretKeys, prefix)
	dropPrefix(pluginKnownKeys, prefix)
	dropPrefix(pluginSecretKeys, prefix)
	for _, note := range notes {
		if note.Key == "" {
			continue
		}
		dotted := prefix + note.Key
		pluginKnownKeys[dotted] = true
		if note.Secret {
			pluginSecretKeys[dotted] = true
		}
	}
	changed := !maps.Equal(beforeKnown, prefixSnapshot(pluginKnownKeys, prefix)) ||
		!maps.Equal(beforeSecret, prefixSnapshot(pluginSecretKeys, prefix))
	if changed {
		pluginDirty[plugin] = true
	}
	return changed
}

// PersistPluginSecretKeys writes plugins noted since the last successful
// write. It merges those plugins into the file under the config lock, so
// another plugin started at the same time keeps the keys it recorded.
// An empty record removes the file.
func PersistPluginSecretKeys() error {
	loadPluginSecretKeys()
	path := filepath.Join(ResolveConfigDir(), pluginSecretFileName)
	unlock, err := acquirePathLock(path)
	if err != nil {
		return err
	}
	defer unlock()

	pluginSecretMu.Lock()
	defer pluginSecretMu.Unlock()
	if len(pluginDirty) == 0 {
		return nil
	}
	mergedKnown, mergedSecret, err := mergeDirtyCatalog(path)
	if err != nil {
		return err
	}
	pluginKnownKeys = mergedKnown
	pluginSecretKeys = mergedSecret
	if err = writeCatalogFile(path, mergedKnown, mergedSecret); err != nil {
		return err
	}
	pluginDirty = map[string]bool{}
	return nil
}

func pluginSecretNoted(key string) bool {
	loadPluginSecretKeys()
	pluginSecretMu.Lock()
	defer pluginSecretMu.Unlock()
	return pluginSecretKeys[key]
}

// pluginDisplayRecord reports whether a plugin setting was advertised as
// secret and whether any descriptor for it has been recorded. Both flags come
// from one snapshot. A key that is not a plugin setting is known and not secret.
func pluginDisplayRecord(key string) (bool, bool) {
	if _, _, ok := splitPluginKey(key); !ok {
		return false, true
	}
	loadPluginSecretKeys()
	pluginSecretMu.Lock()
	defer pluginSecretMu.Unlock()
	return pluginSecretKeys[key], pluginKnownKeys[key]
}

func loadPluginSecretKeys() {
	pluginSecretLoad.Do(func() {
		data, err := os.ReadFile(filepath.Join(ResolveConfigDir(), pluginSecretFileName))
		if err != nil {
			return
		}
		known, secret, ok := decodePluginSettingCatalog(data)
		if !ok {
			return
		}
		pluginSecretMu.Lock()
		defer pluginSecretMu.Unlock()
		for _, key := range known {
			if key != "" {
				pluginKnownKeys[key] = true
			}
		}
		for _, key := range secret {
			if key != "" {
				pluginSecretKeys[key] = true
				pluginKnownKeys[key] = true
			}
		}
	})
}

// decodePluginSettingCatalog accepts the object form and the legacy JSON
// array. A legacy name is both known and secret.
func decodePluginSettingCatalog(data []byte) ([]string, []string, bool) {
	var names []string
	if json.Unmarshal(data, &names) == nil {
		return names, names, true
	}
	var catalog pluginSettingCatalogFile
	if json.Unmarshal(data, &catalog) != nil {
		return nil, nil, false
	}
	return catalog.Known, catalog.Secret, true
}

func prefixSnapshot(keys map[string]bool, prefix string) map[string]bool {
	out := map[string]bool{}
	for key := range keys {
		if strings.HasPrefix(key, prefix) {
			out[key] = true
		}
	}
	return out
}

func dropPrefix(keys map[string]bool, prefix string) {
	for key := range keys {
		if strings.HasPrefix(key, prefix) {
			delete(keys, key)
		}
	}
}

func mapKeys(keys map[string]bool) []string {
	names := make([]string, 0, len(keys))
	for key := range keys {
		names = append(names, key)
	}
	return names
}

// ResetPluginSecretsForTest clears the remembered plugin setting catalog.
func ResetPluginSecretsForTest() {
	pluginSecretMu.Lock()
	defer pluginSecretMu.Unlock()
	pluginSecretKeys = map[string]bool{}
	pluginKnownKeys = map[string]bool{}
	pluginDirty = map[string]bool{}
	pluginSecretLoad = sync.Once{}
}

// mergeDirtyCatalog replaces each dirty plugin on disk with the in-memory
// record. The caller holds pluginSecretMu.
func mergeDirtyCatalog(path string) (map[string]bool, map[string]bool, error) {
	known, secret, err := readCatalogMaps(path)
	if err != nil {
		return nil, nil, err
	}
	for plugin := range pluginDirty {
		prefix := keyPluginsPrefix + plugin + "."
		dropPrefix(known, prefix)
		dropPrefix(secret, prefix)
		copyPrefix(pluginKnownKeys, known, prefix)
		copyPrefix(pluginSecretKeys, secret, prefix)
	}
	return known, secret, nil
}

func readCatalogMaps(path string) (map[string]bool, map[string]bool, error) {
	known := map[string]bool{}
	secret := map[string]bool{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return known, secret, nil
	}
	if err != nil {
		return nil, nil, err
	}
	knownNames, secretNames, ok := decodePluginSettingCatalog(data)
	if !ok {
		return nil, nil, errors.New("plugin setting catalog is invalid")
	}
	for _, key := range knownNames {
		if key != "" {
			known[key] = true
		}
	}
	for _, key := range secretNames {
		if key != "" {
			secret[key] = true
			known[key] = true
		}
	}
	return known, secret, nil
}

func writeCatalogFile(path string, known, secret map[string]bool) error {
	if len(known) == 0 && len(secret) == 0 {
		err := os.Remove(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	knownNames := mapKeys(known)
	secretNames := mapKeys(secret)
	slices.Sort(knownNames)
	slices.Sort(secretNames)
	//nolint:gosec // G117: the file stores key names, never setting values.
	data, err := json.Marshal(pluginSettingCatalogFile{Known: knownNames, Secret: secretNames})
	if err != nil {
		return err
	}
	_, err = writeAtomic(path, data)
	return err
}

func copyPrefix(from, to map[string]bool, prefix string) {
	for key := range from {
		if strings.HasPrefix(key, prefix) {
			to[key] = true
		}
	}
}
