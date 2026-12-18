package cleanup

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// Every persisted UserConfig key must survive the migration, or update wipes it.
func TestAllowedConfigKeysCoverUserConfig(t *testing.T) {
	typ := reflect.TypeOf(config.UserConfig{})
	for i := 0; i < typ.NumField(); i++ {
		name := strings.Split(typ.Field(i).Tag.Get("yaml"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		if !slices.Contains(allowedConfigKeys, name) {
			t.Errorf("config key %q is dropped by the migration", name)
		}
	}
}
