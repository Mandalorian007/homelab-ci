package tmpl

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
)

var checkoutRe = regexp.MustCompile(`^([0-9]+)-[0-9a-f]{7,64}$`)

// PruneCheckouts removes old per-deploy checkouts from serviceDir: it keeps
// the newest `newest` (by deploy id) plus the directories named in keep
// (the current and previous releases). Anything not named
// <deployId>-<sha> is left alone.
func PruneCheckouts(rep agent.Reporter, serviceDir string, newest int, keep ...string) {
	kept := map[string]bool{}
	for _, k := range keep {
		if k != "" {
			kept[filepath.Base(k)] = true
		}
	}
	entries, err := os.ReadDir(serviceDir)
	if err != nil {
		return
	}
	type co struct {
		name string
		id   int
	}
	var all []co
	for _, ent := range entries {
		m := checkoutRe.FindStringSubmatch(ent.Name())
		if !ent.IsDir() || m == nil {
			continue
		}
		id, _ := strconv.Atoi(m[1])
		all = append(all, co{ent.Name(), id})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].id > all[j].id })
	for i, c := range all {
		if i < newest || kept[c.name] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(serviceDir, c.name)); err != nil {
			rep.Logf("warning: could not remove old checkout %s: %v", c.name, err)
		}
	}
}

// CheckoutName is a per-deploy checkout's directory name:
// <deployId>-<first 12 characters of sha>.
func CheckoutName(id int, sha string) string {
	if len(sha) > 12 {
		sha = sha[:12]
	}
	return strconv.Itoa(id) + "-" + sha
}
