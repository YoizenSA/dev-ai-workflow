package skills

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

type CatalogSkill struct {
	ID          string `json:"id"`
	Version     int    `json:"version"`
	Install     string `json:"install"`
	Collection  string `json:"collection"`
	Description string `json:"description"`
	// Source names a skills.sh package ("owner/repo"). A linked skill carries
	// no files: it is installed with `npx skills add`, not from a bundle.
	Source string `json:"source,omitempty"`
}

type bundle struct {
	CatalogSkill
	Files       map[string]string `json:"files"`
	Binary      map[string][]byte `json:"binary_files"`
	Executables []string          `json:"executables"`
}

var skillID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,79}$`)
var portablePart = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)
var reservedPart = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)

func skillRequest(base, key, id string, dst any) error {
	if base == "" || key == "" {
		return errors.New("TokenBank credentials not configured")
	}
	url := strings.TrimRight(base, "/") + "/api/setup/skills"
	if id != "" {
		url += "/" + id
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return errors.New("invalid TokenBank URL")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("TokenBank skills unavailable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("TokenBank skills: HTTP %d", resp.StatusCode)
	}
	const limit = 32 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, dst) != nil {
		return errors.New("invalid TokenBank skills response")
	}
	return nil
}

// Catalog distinguishes an authoritative empty list from unavailable or malformed responses.
func Catalog(base, key string) ([]CatalogSkill, error) {
	var r struct {
		OK     bool
		Skills []CatalogSkill
	}
	if err := skillRequest(base, key, "", &r); err != nil {
		return nil, err
	}
	if !r.OK || r.Skills == nil {
		return nil, errors.New("missing TokenBank catalog")
	}
	seen := map[string]bool{}
	for _, s := range r.Skills {
		if !skillID.MatchString(s.ID) || reservedPart.MatchString(s.ID) || !filepath.IsLocal(s.ID) || seen[s.ID] || s.Version < 1 || (s.Install != "required" && s.Install != "optional") {
			return nil, errors.New("invalid skill metadata")
		}
		seen[s.ID] = true
	}
	return r.Skills, nil
}

const receiptName = ".ywai-tokenbank.json"

type receipt struct {
	ID      string
	Version int
	Digest  string
}

func (b bundle) unpack(dir string) error {
	if strings.TrimSpace(b.Files["SKILL.md"]) == "" {
		return errors.New("missing SKILL.md")
	}
	b.Binary = maps.Clone(b.Binary)
	if b.Binary == nil {
		b.Binary = map[string][]byte{}
	}
	for p, v := range b.Files {
		if _, ok := b.Binary[p]; ok {
			return errors.New("duplicate file")
		}
		b.Binary[p] = []byte(v)
	}
	for _, p := range b.Executables {
		if _, ok := b.Binary[p]; !ok {
			return errors.New("missing executable")
		}
	}
	if len(b.Binary) > 512 {
		return errors.New("too many skill files")
	}
	paths := map[string]bool{}
	for name := range b.Binary {
		key := strings.ToLower(name)
		if len(name) > 240 || !fs.ValidPath(name) || paths[key] {
			return errors.New("invalid or duplicate skill path")
		}
		for _, part := range strings.Split(name, "/") {
			if !portablePart.MatchString(part) || strings.HasSuffix(part, ".") || reservedPart.MatchString(part) {
				return errors.New("unsafe file path")
			}
		}
		paths[key] = true
	}
	for name, data := range b.Binary {
		for parent := filepath.Dir(filepath.FromSlash(name)); parent != "."; parent = filepath.Dir(parent) {
			if paths[strings.ToLower(filepath.ToSlash(parent))] {
				return errors.New("conflicting skill paths")
			}
		}
		rel, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, rel)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		mode := fs.FileMode(0600)
		if slices.Contains(b.Executables, name) {
			mode = 0700
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Hash the complete installed tree, including modes. Never follow user-created links.
func treeDigest(dir string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if IsLinkOrJunction(p) {
			return errors.New("linked skill path")
		}
		if p == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !d.IsDir() && !info.Mode().IsRegular() {
			return errors.New("unsupported skill file")
		}
		if rel == receiptName {
			return nil
		}
		fmt.Fprintf(h, "%q %d ", rel, info.Mode())
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		fmt.Fprintf(h, "%d:", info.Size())
		_, err = io.Copy(h, f)
		return err
	})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

func safeRoot(dir string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	for p := filepath.Clean(dir); ; p = filepath.Dir(p) {
		if IsLinkOrJunction(p) {
			return false
		}
		if filepath.Dir(p) == p {
			return true
		}
	}
}

// Only claim legacy copies when identical to the old seed cache, never by name.
func managed(dir string) (receipt, bool) {
	var r receipt
	if IsLinkOrJunction(dir) || IsLinkOrJunction(filepath.Join(dir, receiptName)) {
		return r, false
	}
	receiptPath := filepath.Join(dir, receiptName)
	if info, e := os.Lstat(receiptPath); e == nil && (!info.Mode().IsRegular() || info.Size() > 4096) {
		return r, false
	}
	data, err := os.ReadFile(receiptPath)
	if os.IsNotExist(err) && hasYwaiExtraMarker(dir) {
		seed := filepath.Join(config.DataSkillsDir(), filepath.Base(dir))
		if !safeRoot(seed) || !hasYwaiExtraMarker(seed) {
			return r, false
		}
		// Older ywai versions overwrote these copies on every update, so an
		// untouched marker is proof enough even when the content lags the seed.
		mine, e1 := os.ReadFile(filepath.Join(dir, extraSkillMarkerFile))
		theirs, e2 := os.ReadFile(filepath.Join(seed, extraSkillMarkerFile))
		if e1 != nil || e2 != nil || string(mine) != string(theirs) {
			return r, false
		}
		r.ID = filepath.Base(dir)
		r.Digest, err = treeDigest(dir)
	} else if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if err != nil || r.ID != filepath.Base(dir) || !skillID.MatchString(r.ID) {
		return r, false
	}
	digest, err := treeDigest(dir)
	return r, err == nil && digest == r.Digest
}

func installBundle(root string, b bundle) error {
	stage, err := os.MkdirTemp(root, ".skill-stage-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err = b.unpack(stage); err != nil {
		return err
	}
	digest, err := treeDigest(stage)
	if err != nil {
		return err
	}
	data, err := json.Marshal(receipt{b.ID, b.Version, digest})
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, receiptName), data, 0600); err != nil {
		return err
	}
	dst := filepath.Join(root, b.ID)
	if _, err = os.Lstat(dst); os.IsNotExist(err) {
		return os.Rename(stage, dst)
	}
	if _, ok := managed(dst); !ok {
		return fmt.Errorf("preserving local skill %s", b.ID)
	}
	old := stage + ".previous"
	if err = os.Rename(dst, old); err != nil {
		return err
	}
	if err = os.Rename(stage, dst); err != nil {
		return errors.Join(err, os.Rename(old, dst))
	}
	return os.RemoveAll(old)
}

var syncLock sync.Mutex

// SyncTokenBank reconciles agent roots after an authenticated inventory response.
// A failed package download never replaces the last working copy. Wanted
// skills linked to skills.sh are not unpacked; they are returned so the
// caller can install them with InstallSkillsSh.
func SyncTokenBank(base, key string, optIn, roots []string, claude string) ([]CatalogSkill, error) {
	return syncTokenBank(base, key, optIn, roots, claude)
}

func syncTokenBank(base, key string, optIn, roots []string, claude string) (linked []CatalogSkill, _ error) {
	syncLock.Lock()
	defer syncLock.Unlock()
	items, err := Catalog(base, key)
	if err != nil {
		return nil, err
	}
	wanted := map[string]CatalogSkill{}
	for _, s := range items {
		if s.Install != "required" && !slices.Contains(optIn, s.ID) {
			continue
		}
		if s.Source != "" {
			linked = append(linked, s)
			continue
		}
		wanted[s.ID] = s
	}
	var issues []error
	cache := map[string]bundle{}
	for _, root := range uniquePaths(roots) {
		if !safeRoot(root) {
			return linked, errors.New("unsafe skills directory")
		}
		if err = os.MkdirAll(root, 0700); err != nil {
			return linked, err
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return linked, err
		}
		for _, e := range entries {
			if _, ok := wanted[e.Name()]; ok || !e.IsDir() {
				continue
			}
			dst := filepath.Join(root, e.Name())
			if _, ok := managed(dst); !ok {
				continue
			}
			if err = os.RemoveAll(dst); err != nil {
				issues = append(issues, err)
				continue
			}
			if root == config.AgentsSkillsDir() && safeRoot(claude) {
				link := filepath.Join(claude, e.Name())
				if target, e := os.Readlink(link); e == nil && target == dst {
					issues = append(issues, os.Remove(link))
				}
			}
		}
		for id, s := range wanted {
			dst := filepath.Join(root, id)
			if r, ok := managed(dst); !ok || r.Version != s.Version {
				if _, e := os.Lstat(dst); !ok && !os.IsNotExist(e) {
					issues = append(issues, fmt.Errorf("preserving local skill %s", id))
					continue
				}
				b, hit := cache[id]
				if !hit {
					var resp struct {
						OK    bool
						Skill bundle
					}
					if err = skillRequest(base, key, id, &resp); err != nil {
						issues = append(issues, err)
						continue
					}
					b = resp.Skill
					if !resp.OK || b.CatalogSkill != s {
						issues = append(issues, fmt.Errorf("inconsistent package %s", id))
						continue
					}
					cache[id] = b
				}
				if err = installBundle(root, b); err != nil {
					issues = append(issues, err)
					continue
				}
			}
			if root == config.AgentsSkillsDir() && claude != "" {
				if !safeRoot(claude) {
					return linked, errors.New("unsafe Claude skills directory")
				}
				if err = os.MkdirAll(claude, 0700); err != nil {
					return linked, err
				}
				link := filepath.Join(claude, id)
				if _, e := os.Lstat(link); os.IsNotExist(e) {
					issues = append(issues, linkSkill(dst, link))
				}
			}
		}
	}
	return linked, errors.Join(issues...)
}
