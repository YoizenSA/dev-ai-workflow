package tokenbank

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// ---------------------------------------------------------------------------
// OpenCode
// ---------------------------------------------------------------------------

// OpenCodeConfigPath is the user-level opencode.json TokenBank configure
// writes. It honors XDG_CONFIG_HOME. Isolated hosts (Orca) set
// OPENCODE_CONFIG_DIR for their own OpenCode process; that must not steal the
// user's catalog, so this resolver ignores it.
func OpenCodeConfigPath() string {
	return filepath.Join(config.OpenCodeUserConfigDir(), "opencode.json")
}

func openCodeConfigPaths() []string {
	primary := OpenCodeConfigPath()
	paths := []string{primary}
	if dir := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG_DIR")); dir != "" {
		extra := filepath.Join(dir, "opencode.json")
		if extra != primary {
			paths = append(paths, extra)
		}
	}
	return paths
}

// ConfigureOpenCode merges the tokenbank provider into opencode.json.
func ConfigureOpenCode(baseURL, apiKey string) error {
	// Fetch config from API
	resp, err := FetchConfig(baseURL, apiKey, "opencode")
	if err != nil {
		return fmt.Errorf("fetching opencode config: %w", err)
	}

	// Parse the config from API
	var newConfig map[string]interface{}
	if err := json.Unmarshal(resp.Config, &newConfig); err != nil {
		return fmt.Errorf("parsing opencode config: %w", err)
	}

	// The opencode.json section is always the v2 `providers` shape; TokenBank
	// serves the v1 `provider` payload, so prune it in that shape and
	// translate afterwards.
	if modelsResp, err := FetchModels(baseURL, apiKey); err == nil {
		injectModelLimits(newConfig, modelsResp.Models, "provider")
	} else {
		fmt.Printf("  ⚠ Warning: could not fetch model limits: %v\n", err)
	}
	sectionKey := "providers"
	toV2Providers(newConfig)

	var lastPath string
	for _, configPath := range openCodeConfigPaths() {
		existing, err := ReadJSONFile(configPath)
		if err != nil {
			return err
		}

		// Deep merge, then let the (GET-pruned) API provider own the slot so
		// models dropped upstream are removed instead of lingering. The v1
		// copy older runs wrote under `provider` is dropped; other v1
		// providers are the user's.
		merged := DeepMerge(existing, newConfig)
		replaceOwnedProvider(merged, newConfig, sectionKey, "opencode-admin")
		if v1, ok := merged["provider"].(map[string]interface{}); ok {
			delete(v1, "opencode-admin")
			if len(v1) == 0 {
				delete(merged, "provider")
			}
		}

		if err := WriteJSONFile(configPath, merged); err != nil {
			return err
		}
		lastPath = configPath
		fmt.Printf("  ✓ OpenCode configured: %s\n", configPath)
	}

	if lastPath != "" {
		fmt.Printf("    Provider: opencode-admin → %s/v1\n", resp.Origin)
	}
	return nil
}

// replaceOwnedProvider makes the API response authoritative for the one
// provider ywai owns. DeepMerge only ever adds and overwrites keys, so a model
// the API stopped returning would survive in the local config forever and keep
// being offered by the agent long after TokenBank dropped it. Everything
// outside providerKey — other providers, and the user's own settings — is left
// exactly as the merge produced it.
func replaceOwnedProvider(merged, fresh map[string]interface{}, sectionKey, providerKey string) {
	freshSection, ok := fresh[sectionKey].(map[string]interface{})
	if !ok {
		return
	}
	freshProvider, ok := freshSection[providerKey].(map[string]interface{})
	if !ok {
		return
	}
	mergedSection, ok := merged[sectionKey].(map[string]interface{})
	if !ok {
		mergedSection = map[string]interface{}{}
		merged[sectionKey] = mergedSection
	}
	mergedSection[providerKey] = freshProvider
}

// toV2Providers moves the v1 `provider` section into v2 `providers`. v2
// ignores npm (the session fails with "Unsupported package"), reads settings
// instead of options, and drops a model whose variants are a map.
// ponytail: v1 model flags (tool_call, modalities, ...) stay; v2 tolerates
// them. capabilities carries the part v2 actually reads.
func toV2Providers(config map[string]interface{}) {
	v1, _ := config["provider"].(map[string]interface{})
	delete(config, "provider")
	if len(v1) == 0 {
		return
	}
	v2, _ := config["providers"].(map[string]interface{})
	if v2 == nil {
		v2 = map[string]interface{}{}
		config["providers"] = v2
	}
	for id, raw := range v1 {
		p, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if npm, _ := p["npm"].(string); strings.HasPrefix(npm, "@ai-sdk/") {
			p["package"] = "@opencode/ai/providers/" + strings.TrimPrefix(npm, "@ai-sdk/")
			delete(p, "npm")
		}
		if opts, ok := p["options"]; ok {
			p["settings"] = opts
			delete(p, "options")
		}
		models, _ := p["models"].(map[string]interface{})
		for _, rawModel := range models {
			if m, ok := rawModel.(map[string]interface{}); ok {
				toV2Model(m)
			}
		}
		v2[id] = p
	}
}

func toV2Model(m map[string]interface{}) {
	if variants, ok := m["variants"].(map[string]interface{}); ok {
		ids := make([]string, 0, len(variants))
		for id := range variants {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		list := make([]interface{}, 0, len(ids))
		for _, id := range ids {
			list = append(list, map[string]interface{}{"id": id, "settings": variants[id]})
		}
		m["variants"] = list
	}
	caps := map[string]interface{}{}
	if tools, ok := m["tool_call"].(bool); ok {
		caps["tools"] = tools
	}
	if mods, ok := m["modalities"].(map[string]interface{}); ok {
		for _, k := range []string{"input", "output"} {
			if v, ok := mods[k]; ok && v != nil {
				caps[k] = v
			}
		}
	}
	if len(caps) > 0 {
		m["capabilities"] = caps
	}
}

// injectModelLimits inyecta limit.context y limit.output en cada modelo
// del provider opencode-admin dentro del config map.
func injectModelLimits(config map[string]interface{}, models []ModelInfo, sectionKey string) {
	provider, _ := config[sectionKey].(map[string]interface{})
	if provider == nil {
		return
	}
	admin, _ := provider["opencode-admin"].(map[string]interface{})
	if admin == nil {
		return
	}
	modelsSection, _ := admin["models"].(map[string]interface{})
	if modelsSection == nil {
		return
	}

	// GET /v1/models is the catalog. An empty fetch is a fail-safe:
	// never wipe the local list because the API returned nothing.
	if len(models) > 0 {
		allowed := make(map[string]struct{}, len(models))
		for _, m := range models {
			if m.ID != "" {
				allowed[m.ID] = struct{}{}
			}
		}
		for id := range modelsSection {
			if _, ok := allowed[id]; !ok {
				delete(modelsSection, id)
			}
		}
	}

	for _, m := range models {
		entry, ok := modelsSection[m.ID].(map[string]interface{})
		if !ok {
			continue
		}

		hasCtx := m.MaxInputTokens > 0
		hasOut := m.MaxOutputToken > 0
		if hasCtx || hasOut {
			limit := make(map[string]interface{})
			if hasCtx {
				limit["context"] = m.MaxInputTokens
			}
			if hasOut {
				limit["output"] = m.MaxOutputToken
			}
			entry["limit"] = limit
		}

		// Inject additional capability flags.
		// Kimi models (Moonshot upstream) reject the `temperature` parameter
		// and respond 502 Bad Gateway, so disable it for them while keeping
		// reasoning/variants intact. All other models accept temperature.
		entry["reasoning"] = true
		entry["temperature"] = !isKimiModel(m.ID)
		entry["tool_call"] = true

		// Respect TokenBank vision/modalities metadata. Forcing every model to
		// accept images makes OpenCode send media natively to text-only models
		// (e.g. deepseek-v4-flash) and TokenBank returns 502 Upstream error.
		// Text-only models keep attachment=false so vision-bridge can analyze
		// attached images via a vision model instead of a broken native path.
		applyVisionCapabilities(entry, m)
	}
}

// applyVisionCapabilities sets attachment + modalities from TokenBank metadata.
// Prefer explicit modalities from the API; fall back to the vision flag.
func applyVisionCapabilities(entry map[string]interface{}, m ModelInfo) {
	input := []string{"text"}
	output := []string{"text"}
	if m.Modalities != nil {
		if len(m.Modalities.Input) > 0 {
			input = m.Modalities.Input
		}
		if len(m.Modalities.Output) > 0 {
			output = m.Modalities.Output
		}
	} else if m.Vision {
		input = []string{"text", "audio", "image", "video", "pdf"}
	}

	supportsMedia := m.Vision
	for _, mod := range input {
		switch mod {
		case "image", "audio", "video", "pdf":
			supportsMedia = true
		}
	}

	entry["attachment"] = supportsMedia
	entry["modalities"] = map[string]interface{}{
		"input":  input,
		"output": output,
	}
}

// isKimiModel reports whether a model ID belongs to the Kimi (Moonshot)
// family, whose upstream gateway returns 502 when `temperature` is sent.
func isKimiModel(id string) bool {
	return strings.HasPrefix(strings.ToLower(id), "kimi")
}

// ---------------------------------------------------------------------------
// Pi
// ---------------------------------------------------------------------------

// Pi config path.
func PiConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".pi", "agent", "models.json")
}

// ConfigurePi merges the tokenbank provider into Pi's models.json.
func ConfigurePi(baseURL, apiKey string) error {
	configPath := PiConfigPath()

	// Fetch config from API
	resp, err := FetchConfig(baseURL, apiKey, "pi")
	if err != nil {
		return fmt.Errorf("fetching pi config: %w", err)
	}

	// Parse the config from API
	var newConfig map[string]interface{}
	if err := json.Unmarshal(resp.Config, &newConfig); err != nil {
		return fmt.Errorf("parsing pi config: %w", err)
	}

	if modelsResp, err := FetchModels(baseURL, apiKey); err == nil {
		prunePiModels(newConfig, modelsResp.Models)
	}

	// Read existing config
	existing, err := ReadJSONFile(configPath)
	if err != nil {
		return err
	}

	// Deep merge, then let the API response own providers.tokenbank-proxy
	// outright so models dropped upstream are removed instead of lingering.
	merged := DeepMerge(existing, newConfig)
	replaceOwnedProvider(merged, newConfig, "providers", OmpProviderID)

	// Write
	if err := WriteJSONFile(configPath, merged); err != nil {
		return err
	}

	fmt.Printf("  ✓ Pi configured: %s\n", configPath)
	fmt.Printf("    Provider: tokenbank-proxy → %s/v1\n", resp.Origin)
	return nil
}

func prunePiModels(config map[string]interface{}, catalog []ModelInfo) {
	if len(catalog) == 0 {
		return
	}
	allowed := make(map[string]struct{}, len(catalog))
	for _, m := range catalog {
		if m.ID != "" {
			allowed[m.ID] = struct{}{}
		}
	}
	providers, _ := config["providers"].(map[string]interface{})
	proxy, _ := providers[OmpProviderID].(map[string]interface{})
	if proxy == nil {
		return
	}
	raw, _ := proxy["models"].([]interface{})
	kept := make([]interface{}, 0, len(catalog))
	for _, item := range raw {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := m["id"].(string)
		if _, ok := allowed[id]; ok {
			kept = append(kept, item)
		}
	}
	proxy["models"] = kept
}

// ---------------------------------------------------------------------------
// OMP (oh-my-pi)
// ---------------------------------------------------------------------------

// OmpProviderID is the provider key written into ~/.omp/agent/models.yml.
const OmpProviderID = "tokenbank-proxy"

// OmpConfigPath returns ~/.omp/agent/models.yml (OMP's preferred models file).
func OmpConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".omp", "agent", "models.yml")
}

// ConfigureOmp merges the TokenBank OpenAI-compatible proxy into OMP's models.yml.
//
// TokenBank does not need a dedicated "omp" setup target: we build a valid
// openai-completions provider from GET /v1/models + credentials.
// Existing providers in models.yml are preserved; tokenbank-proxy is replaced.
func ConfigureOmp(baseURL, apiKey string) error {
	configPath := OmpConfigPath()

	modelsResp, err := FetchModels(baseURL, apiKey)
	if err != nil {
		return fmt.Errorf("fetching models for omp: %w", err)
	}

	origin := strings.TrimRight(modelsResp.Origin, "/")
	if origin == "" {
		origin = strings.TrimRight(baseURL, "/")
	}
	v1Base := origin + "/v1"

	provider := BuildOmpTokenBankProvider(v1Base, apiKey, modelsResp.Models)

	existing, err := ReadYAMLFile(configPath)
	if err != nil {
		return err
	}
	if existing == nil {
		existing = map[string]interface{}{}
	}

	providers, _ := existing["providers"].(map[string]interface{})
	if providers == nil {
		providers = map[string]interface{}{}
	}
	providers[OmpProviderID] = provider
	existing["providers"] = providers

	if err := WriteYAMLFile(configPath, existing); err != nil {
		return err
	}

	fmt.Printf("  ✓ OMP configured: %s\n", configPath)
	fmt.Printf("    Provider: %s → %s\n", OmpProviderID, v1Base)
	fmt.Printf("    Models: %d (use: omp models %s  or  /model %s/<id>)\n",
		len(modelsResp.Models), OmpProviderID, OmpProviderID)
	return nil
}

// BuildOmpTokenBankProvider builds the OMP models.yml provider entry for TokenBank.
func BuildOmpTokenBankProvider(v1Base, apiKey string, models []ModelInfo) map[string]interface{} {
	modelEntries := make([]interface{}, 0, len(models))
	for _, m := range models {
		name := m.Name
		if name == "" {
			name = m.ID
		}
		entry := map[string]interface{}{
			"id":   m.ID,
			"name": name,
			"api":  "openai-completions",
		}
		if m.MaxInputTokens > 0 {
			entry["contextWindow"] = m.MaxInputTokens
		} else {
			entry["contextWindow"] = 128000
		}
		if m.MaxOutputToken > 0 {
			entry["maxTokens"] = m.MaxOutputToken
		} else {
			entry["maxTokens"] = 16384
		}
		// input modalities
		inputs := []interface{}{"text"}
		if IsVisionModel(m) {
			inputs = append(inputs, "image")
		}
		entry["input"] = inputs
		entry["cost"] = map[string]interface{}{
			"input":      0,
			"output":     0,
			"cacheRead":  0,
			"cacheWrite": 0,
		}
		modelEntries = append(modelEntries, entry)
	}

	return map[string]interface{}{
		"baseUrl":    v1Base,
		"apiKey":     apiKey, // OMP: env name if set, else literal token
		"api":        "openai-completions",
		"authHeader": true,
		"models":     modelEntries,
	}
}

// ReadYAMLFile reads a YAML object file. Missing file → empty map.
func ReadYAMLFile(path string) (map[string]interface{}, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]interface{}{}, nil
		}
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	data = []byte(strings.TrimLeft(string(data), "\ufeff"))
	var result map[string]interface{}
	if err := yaml.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if result == nil {
		result = map[string]interface{}{}
	}
	return result, nil
}

// WriteYAMLFile writes a YAML file with backup of the previous contents.
func WriteYAMLFile(path string, data interface{}) error {
	if _, err := os.Stat(path); err == nil {
		backup := path + ".bak"
		if err := os.Rename(path, backup); err != nil {
			return fmt.Errorf("backing up %s: %w", path, err)
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating directory %s: %w", dir, err)
	}
	content, err := yaml.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshaling YAML: %w", err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// ConfigureAll configures all detected agents.
// ---------------------------------------------------------------------------

// ConfigureAll configures all agents with the given tokenbank credentials.
// Returns a list of errors for agents that failed.
func ConfigureAll(baseURL, apiKey string) []error {
	var errors []error

	agents := []struct {
		name string
		fn   func(string, string) error
	}{
		{"opencode", ConfigureOpenCode},
		{"pi", ConfigurePi},
		{"omp", ConfigureOmp},
	}

	for _, agent := range agents {
		if err := agent.fn(baseURL, apiKey); err != nil {
			errors = append(errors, fmt.Errorf("%s: %w", agent.name, err))
		}
	}

	return errors
}

// OpenCodeProviderID is the provider key ConfigureOpenCode owns in opencode.json.
const OpenCodeProviderID = "opencode-admin"

// SetOpenCodeDefaultModel writes OpenCode's root `model` as
// "<OpenCodeProviderID>/<id>". Without force it only replaces an empty value
// or the one ywai set before (prevID), so a user's own pick survives.
func SetOpenCodeDefaultModel(id, prevID string, force bool) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	want := OpenCodeProviderID + "/" + id
	paths := openCodeConfigPaths()
	paths[0] = config.FindJSONCPath(filepath.Dir(paths[0]), "opencode")
	for _, path := range paths {
		root, err := ReadJSONFile(path)
		if err != nil {
			return err
		}
		cur, _ := root["model"].(string)
		cur = strings.TrimSpace(cur)
		if cur == want {
			continue
		}
		if !force && cur != "" && (prevID == "" || cur != OpenCodeProviderID+"/"+strings.TrimSpace(prevID)) {
			continue
		}
		root["model"] = want
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := config.WriteJSONC(path, root); err != nil {
			return err
		}
	}
	return nil
}
