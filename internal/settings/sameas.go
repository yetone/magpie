package settings

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/catalog"
)

// The catalog hears what the user said a model is the same as
// (ModelSameAs) for every spec it gives of a model it doesn't list by its
// own id: the window, the reply limit, the levels and images (pinmmis on
// X: a relay's model renamed "ds.4.1(WB)" had none of deepseek-v4.1-flash's).
func init() { catalog.UserSame = SameAsBare }

// sameMemo is the bare-id index of the ModelSameAs map last read, kept
// while SharedModelSameAs hands out that same map.
var sameMemo struct {
	sync.Mutex
	of    map[string]string
	index map[string]string
}

// SameAsBare is the model the user said a model of this bare id is the
// same as, at any provider: the first, by provider id, of those saying so.
func SameAsBare(bare string) (string, bool) {
	return SameAsBareIn(SharedModelSameAs(), bare)
}

// SameAsBareIn is SameAsBare over same already read by the caller (e.g.
// provider.HeldSettings while a request holds the catalog, avoiding repeated
// disk reads of a freshly written settings.json).
func SameAsBareIn(same map[string]string, bare string) (string, bool) {
	if len(same) == 0 {
		return "", false
	}
	sameMemo.Lock()
	defer sameMemo.Unlock()
	if sameMemo.of == nil || reflect.ValueOf(sameMemo.of).UnsafePointer() != reflect.ValueOf(same).UnsafePointer() {
		index := map[string]string{}
		for _, k := range slices.Sorted(maps.Keys(same)) {
			// a model priced like another from any provider ("*/…",
			// the Usage page's Set price…) borrows its price only
			if strings.HasPrefix(k, AnyProvider) {
				continue
			}
			_, model, ok := strings.Cut(k, "/")
			v := strings.TrimSpace(same[k])
			if !ok || model == "" || model == "*" || v == "" {
				continue
			}
			b := strings.ToLower(model)
			if i := strings.LastIndexByte(b, '/'); i >= 0 {
				b = b[i+1:]
			}
			if _, had := index[b]; !had {
				index[b] = v
			}
		}
		sameMemo.of, sameMemo.index = same, index
	}
	v, ok := sameMemo.index[bare]
	return v, ok
}
