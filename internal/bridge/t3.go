package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// T3SettingsPath is T3 Code's current server settings, not Electron's UI state.
// T3CODE_HOME has the same meaning as in T3's CLI launcher.
func T3SettingsPath() string {
	home := os.Getenv("T3CODE_HOME")
	if home == "" {
		home = filepath.Join(fsx.Home(), ".t3")
	}
	return filepath.Join(fsx.Abs(home), "userdata", "settings.json")
}

type Variable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// T3Instance uses the existing-CLI driver. Managed T3 accounts own their login
// elsewhere and cannot be connected by copying auth.json or a refresh token.
type T3Instance struct {
	Driver      string            `json:"driver"`
	DisplayName string            `json:"displayName"`
	Enabled     bool              `json:"enabled"`
	Environment []Variable        `json:"environment"`
	Config      map[string]string `json:"config"`
}

// T3Connection maps an aims account to its T3 instance and suggested native CLI fields.
type T3Connection struct {
	Selection
	InstanceID string `json:"instanceId"`
	BinaryPath string `json:"binaryPath"`
	HomePath   string `json:"homePath"`
}

// T3Plan is additive. Existing instances, model choices, threads, and all
// unknown settings remain unchanged. JSON includes only credential-free new
// entries; Merged returns the full document for a private, separate output file.
type T3Plan struct {
	Settings    string                `json:"settingsPath"`
	Add         []string              `json:"add"`
	Reuse       []string              `json:"reuse"`
	Connections []T3Connection        `json:"connections"`
	Warnings    []string              `json:"warnings,omitempty"`
	Instances   map[string]T3Instance `json:"providerInstances"`
	document    map[string]json.RawMessage
	existing    map[string]json.RawMessage
}

// PlanT3 reads settings but never modifies them. Malformed input and reserved
// ID collisions are errors, rather than an excuse to replace an account.
func PlanT3(cfg *config.Config, settings string, only *Selection) (*T3Plan, error) {
	p := &T3Plan{Settings: fsx.Abs(settings), Add: []string{}, Reuse: []string{},
		Instances: map[string]T3Instance{}, document: map[string]json.RawMessage{}, existing: map[string]json.RawMessage{}}
	b, err := readSettings(p.Settings)
	if err != nil {
		return nil, fmt.Errorf("read T3 settings: %w", err)
	}
	if b != nil {
		if err := json.Unmarshal(b, &p.document); err != nil || p.document == nil {
			return nil, fmt.Errorf("%s must contain a JSON object; it has not been changed", p.Settings)
		}
		if raw, ok := p.document["providerInstances"]; ok {
			if err := json.Unmarshal(raw, &p.existing); err != nil || p.existing == nil {
				return nil, fmt.Errorf("T3 providerInstances must be a JSON object; settings have not been changed")
			}
		}
	}
	keys := slices.Sorted(maps.Keys(p.existing))
	for _, a := range tools.All() {
		for _, name := range cfg.Tools[a.ID()].Order {
			if only != nil && (only.Tool != a.ID() || only.Profile != name) {
				continue
			}
			instance, err := t3Instance(cfg, a, name)
			if err != nil {
				return nil, err
			}
			id := t3InstanceID(instance.Driver, name)
			if raw, reserved := p.existing[id]; reserved {
				if !sameT3Login(raw, cfg, a, name, true) || !compatibleT3Routing(raw, instance, a.Layout(), true) {
					return nil, fmt.Errorf("T3 instance %q already exists with different settings for its login or routing; review the existing connection before exporting", id)
				}
			} else {
				for _, k := range keys {
					raw := p.existing[k]
					if !sameT3Login(raw, cfg, a, name, false) {
						continue
					}
					if len(k) > t3IDMax {
						p.Warnings = append(p.Warnings, fmt.Sprintf("%s/%s: T3 can ignore its whole settings file because of the long instance ID %q; remove that instance from it", a.ID(), name, k))
						continue
					}
					if !compatibleT3Routing(raw, instance, a.Layout(), false) {
						p.Warnings = append(p.Warnings, fmt.Sprintf("%s/%s: T3 instance %q has a conflicting routing override; kept it separate", a.ID(), name, k))
						continue
					}
					id = k
					break
				}
			}
			if _, exists := p.existing[id]; exists {
				p.Reuse = append(p.Reuse, id)
			} else {
				p.Instances[id] = instance
				p.Add = append(p.Add, id)
			}
			p.Connections = append(p.Connections, T3Connection{Selection: Selection{a.ID(), name}, InstanceID: id, BinaryPath: instance.Config["binaryPath"], HomePath: instance.Config["homePath"]})
			if a.ID() == "claude" && cfg.HomeEnv(a.ID(), name) == "" {
				var existing storedT3Instance
				if raw := p.existing[id]; raw != nil {
					_ = json.Unmarshal(raw, &existing)
				}
				w := "start the T3 server with CLAUDE_CONFIG_DIR unset so the native CLI uses this default login and its plugins"
				if _, present := existing.variable(a.Layout().HomeEnv); present {
					w = "remove the empty CLAUDE_CONFIG_DIR row from this T3 instance, then " + w
				}
				p.Warnings = append(p.Warnings, "claude/"+name+": "+w)
			}
		}
	}
	if len(p.Add)+len(p.Reuse) == 0 {
		if only != nil {
			return nil, fmt.Errorf("no %s profile %q", only.Tool, only.Profile)
		}
		return nil, fmt.Errorf("no aims profiles to connect (see: aims init)")
	}
	for _, r := range Inspect(cfg, nil) {
		for _, pr := range r.Profiles {
			if only != nil && (only.Tool != r.Tool || only.Profile != pr.Name) {
				continue
			}
			for _, w := range pr.Warnings {
				p.Warnings = append(p.Warnings, string(r.Tool)+"/"+pr.Name+": "+w)
			}
		}
	}
	return p, nil
}

// t3IDMax is T3's limit: one longer instance ID makes T3 0.1.17 ignore the
// whole settings file.
const t3IDMax = 64

// t3InstanceID names the instance of a profile. A reversible, collision-free
// encoding also handles dots and case in profile names without accidentally
// merging two accounts. A name too long for it gets a hash, after an "h" that
// no encoded name starts with.
func t3InstanceID(driver, name string) string {
	id := driver + "_aims_" + hex.EncodeToString([]byte(name))
	if len(id) > t3IDMax {
		sum := sha256.Sum256([]byte(name))
		id = driver + "_aims_h" + hex.EncodeToString(sum[:8])
	}
	return id
}

func t3Instance(cfg *config.Config, a tool.Adapter, name string) (T3Instance, error) {
	if err := profiles.RequireIsolation(cfg, a, name); err != nil {
		return T3Instance{}, err
	}
	id, l := a.ID(), a.Layout()
	p := cfg.Tools[id].Profiles[name]
	if !config.ValidName(name) {
		return T3Instance{}, fmt.Errorf("invalid %s profile name %q", id, name)
	}
	if len(p.Env) != 0 {
		return T3Instance{}, fmt.Errorf("%s/%s has custom environment settings; use aims exec or configure its T3 instance manually (profile environment and credentials are never exported)", id, name)
	}
	home := cfg.HomeEnv(id, name)
	if id == "claude" && home != "" && !filepath.IsAbs(home) {
		return T3Instance{}, fmt.Errorf("claude/%s uses a relative or tilde home; T3 expands it and would change its keychain identity; use aims exec instead", name)
	}
	root := LauncherRoot()
	manifest, manifestErr := ReadLaunchers(root)
	self, err := os.Executable()
	if err != nil {
		return T3Instance{}, err
	}
	bin, err := NativeBinary(a, root, self, manifest)
	if err != nil {
		if manifestErr != nil {
			return T3Instance{}, manifestErr
		}
		if profiles.Bin(a) != "" {
			return T3Instance{}, err
		}
		bin = l.Bin // The server can have a different PATH from this process.
		if override := os.Getenv(l.BinEnv); override != "" {
			if !filepath.IsAbs(override) && strings.ContainsAny(override, `/\`) {
				override = fsx.Abs(override)
			}
			bin = override
		}
	}
	i := T3Instance{Driver: string(id), DisplayName: "aims · " + a.Title() + " / " + name, Enabled: true,
		Config: map[string]string{"binaryPath": bin, "homePath": home}}
	if id == "claude" {
		i.Driver = "claudeAgent"
		// T3 trims and normalizes homePath. Preserve a noncanonical keychain
		// identity through the literal environment variable instead.
		if home != "" && (strings.TrimSpace(home) != home || filepath.Clean(home) != home) {
			i.Config["homePath"] = ""
		}
	} else {
		i.Config["homePath"] = cfg.Dir(id, name)
		i.Config["setupMode"], i.Config["shadowHomePath"] = "existing", ""
	}
	m := routing(cfg, a, name)
	// Claude uses the presence of this variable for plugin discovery. T3
	// transmits an empty value literally and cannot unset a server variable.
	if id == "claude" && home == "" {
		delete(m, l.HomeEnv)
	}
	for _, k := range l.ConflictingEnv {
		m[k] = ""
	}
	m[config.HomeVar] = config.Home()
	m[config.PinVar(id)] = name
	m[profiles.SessionVar] = string(id) + ":" + name
	m[profiles.ModeVar] = string(profiles.Unwatched)
	m[profiles.RunVar] = ""
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		i.Environment = append(i.Environment, Variable{k, m[k]})
	}
	return i, nil
}

type storedT3Variable struct {
	Name      string          `json:"name"`
	Value     *string         `json:"value"`
	Sensitive bool            `json:"sensitive"`
	Redacted  bool            `json:"valueRedacted"`
	Secret    json.RawMessage `json:"secret"`
}

type storedT3Instance struct {
	Driver      string             `json:"driver"`
	Enabled     *bool              `json:"enabled"`
	Environment []storedT3Variable `json:"environment"`
	Config      struct {
		Home   string `json:"homePath"`
		Shadow string `json:"shadowHomePath"`
		Mode   string `json:"setupMode"`
	} `json:"config"`
}

func (i storedT3Instance) variable(key string) (v storedT3Variable, found bool) {
	for _, entry := range slices.Backward(i.Environment) {
		if entry.Name == key || runtime.GOOS == "windows" && strings.EqualFold(entry.Name, key) {
			return entry, true
		}
	}
	return v, false
}

func (v storedT3Variable) literal() (string, bool) {
	if v.Value == nil || v.Redacted || v.Sensitive || len(v.Secret) > 0 && string(v.Secret) != "null" {
		return "", false
	}
	return *v.Value, true
}

// sameT3Login recognizes a configured direct CLI. A managed account, shared
// transcript path or opaque credential override cannot establish identity.
func sameT3Login(raw json.RawMessage, cfg *config.Config, a tool.Adapter, name string, reserved bool) bool {
	var i storedT3Instance
	if json.Unmarshal(raw, &i) != nil || i.Enabled != nil && !*i.Enabled || i.Config.Mode == "managed" || i.Config.Shadow != "" {
		return false
	}
	driver := string(a.ID())
	if a.ID() == "claude" {
		driver = "claudeAgent"
	}
	if i.Driver != driver {
		return false
	}
	for _, key := range a.Layout().ConflictingEnv {
		if v, found := i.variable(key); found {
			if value, known := v.literal(); !known || value != "" {
				return false
			}
		}
	}
	got := i.Config.Home
	if a.ID() == "claude" {
		got = strings.TrimSpace(got)
	}
	if strings.TrimSpace(got) != "" {
		if !filepath.IsAbs(got) && got != "~" && !strings.HasPrefix(got, "~/") {
			return false
		}
		got = fsx.Abs(got)
	} else {
		v, found := i.variable(a.Layout().HomeEnv)
		if !found {
			// A generated default Claude instance intentionally inherits the
			// server's home. Its reserved ID and routing are checked together.
			// A manual connection with no home information is ambiguous.
			return reserved && a.ID() == "claude" && cfg.HomeEnv(a.ID(), name) == ""
		}
		value, known := v.literal()
		if !known {
			return false
		}
		got = value
	}
	if a.ID() == "codex" && filepath.IsAbs(got) {
		return filepath.Clean(got) == cfg.Dir(a.ID(), name)
	}
	return got == cfg.HomeEnv(a.ID(), name)
}

// Generated instances must retain all routing variables. Manual instances may
// inherit them, but any explicit override must agree with the selected profile.
func compatibleT3Routing(raw json.RawMessage, want T3Instance, l tool.Layout, requireAll bool) bool {
	var i storedT3Instance
	if json.Unmarshal(raw, &i) != nil {
		return false
	}
	for _, w := range want.Environment {
		// sameT3Login checked T3's effective home, and what Claude asks about
		// another account's conversation is not routing.
		if w.Name == l.HomeEnv || w.Name == l.OtherAccountEnv {
			continue
		}
		v, found := i.variable(w.Name)
		if !found && !requireAll {
			continue
		}
		value, known := v.literal()
		if !found || !known || value != w.Value {
			return false
		}
	}
	return true
}

// Merged returns a separate replacement document, retaining all original
// fields and provider instances. It never copies any auth file.
func (p *T3Plan) Merged() ([]byte, error) {
	instances := make(map[string]json.RawMessage, len(p.existing)+len(p.Instances))
	for k, v := range p.existing {
		instances[k] = v
	}
	for k, v := range p.Instances {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		instances[k] = b
	}
	b, err := json.Marshal(instances)
	if err != nil {
		return nil, err
	}
	doc := make(map[string]json.RawMessage, len(p.document)+1)
	for k, v := range p.document {
		doc[k] = v
	}
	doc["providerInstances"] = b
	out, err := json.MarshalIndent(doc, "", "  ")
	return append(out, '\n'), err
}

// WriteNew writes a private export file and refuses every existing path,
// including dangling symlinks. The live settings file is never a destination.
func WriteNew(path string, data []byte) error {
	f, err := fsx.CreatePrivateFile(fsx.Abs(path))
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
