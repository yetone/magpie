package provider

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// FaviconFor finds the site behind a provider's base URL and keeps its icon
// like a picture picked by hand (#12). The API's own host is asked first,
// then the domains it sits under (api.deepseek.com, then deepseek.com),
// since an API host seldom has a page of its own. On each, the home page's
// <link rel="icon"> pictures come before /favicon.ico. Only public https
// hosts are reached, as for an import link's icon.
//
// A new-api or one-api site names its logo only in /api/status, which its
// page's script reads to set the tab's icon; the page itself names none, or
// the panel's own /logo.png, and its /favicon.ico is the panel's too, the
// same on every such site (wiixdede on X: every relay got new-api's icon).
// Its logo is taken from there, or one its page was given by hand, and one
// with neither gets name's first letters on a tile.
func FaviconFor(ctx context.Context, base, name string) (string, error) {
	sites, err := faviconSites(base)
	if err != nil {
		return "", err
	}
	return favicon(ctx, guardClient(), sites, name, iconURL)
}

// IconFromURL keeps the picture at an address the user typed for a custom
// provider, since many sites have no /favicon.ico (usrname1833). It is
// fetched as a site's icon is: a public https host only, through the guarded
// client, within fetchIcon's time and MaxIcon, and kept only when StoreIcon
// knows it as a picture. An address that answers with a web page is taken as
// the vendor's website (big fish on Discord: type https://www.deepseek.com,
// as Bitwarden takes a site), and that site's icon is looked for as
// FaviconFor does, on the page's own origin; a bare www.deepseek.com is taken
// as its https address. With no address, or one that fails, it keeps the
// letter tile of name (or of base's site) instead, and failed says why.
func IconFromURL(ctx context.Context, raw, name, base string) (icon, failed string, err error) {
	return iconFromURL(ctx, guardClient(), raw, cmp.Or(strings.TrimSpace(name), siteLabel(base)), iconURL)
}

func iconFromURL(ctx context.Context, c *http.Client, raw, name string, check func(string) (string, error)) (icon, failed string, err error) {
	if raw = strings.TrimSpace(raw); raw != "" {
		if !strings.Contains(raw, "://") && !strings.ContainsAny(raw, " @") {
			// a site's name, typed as most people know it
			if u, err := url.Parse("https://" + raw); err == nil && strings.Contains(u.Hostname(), ".") {
				raw = u.String()
			}
		}
		u, err := check(raw)
		var page *pageError
		if err != nil {
			failed = fmt.Sprintf("%s is not an https address on a public host", raw)
		} else if icon, err = fetchIcon(ctx, c, u); err == nil {
			return icon, "", nil
		} else if errors.As(err, &page) {
			// a website: the icon its site names, on the origin it was
			// served from (after any redirect), vetted as any address is
			site, cerr := check(page.origin)
			if cerr != nil {
				failed = fmt.Sprintf("%s is not an https address on a public host", page.origin)
			} else if icon, err = favicon(ctx, c, []string{strings.TrimSuffix(site, "/")}, name, check); err == nil {
				return icon, "", nil
			} else {
				failed = err.Error()
			}
		} else {
			failed = err.Error()
		}
	}
	icon, err = letterIcon(name)
	return icon, failed, err
}

// faviconSites are the https origins to look on for base's icon: its host
// with its port, then each domain above it down to the registrable one
// (SiteOf). Never one above that: x.com.cn's icon isn't com.cn's, nor is
// a.vercel.app's Vercel's.
func faviconSites(base string) ([]string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("type the provider's base URL first: its site's icon is looked for there")
	}
	host := u.Hostname()
	if local(host) {
		return nil, errors.New("the base URL is on this computer or the local network; its icon can't be fetched")
	}
	sites := []string{"https://" + u.Host}
	if p := u.Port(); p != "" {
		sites = append(sites, "https://"+strings.TrimSuffix(u.Host, ":"+p))
	}
	if site := SiteOf(host); site != "" { // none for an IP
		// only while h is below site, so it ends whatever the host is:
		// SiteOf reads past a full-width space that h still has
		for h := strings.TrimSuffix(strings.ToLower(host), "."); strings.HasSuffix(h, "."+site); {
			_, h, _ = strings.Cut(h, ".")
			sites = append(sites, "https://"+h)
		}
	}
	return sites, nil
}

// favicon is siteFavicon with name's letters, or the panel's own name's,
// for a panel with no logo of its own.
func favicon(ctx context.Context, c *http.Client, sites []string, name string, check func(string) (string, error)) (string, error) {
	icon, err := siteFavicon(ctx, c, sites, check)
	if panel := (*plainPanel)(nil); errors.As(err, &panel) {
		return letterIcon(cmp.Or(strings.TrimSpace(name), panel.name))
	}
	return icon, err
}

// plainPanel is siteFavicon's answer for a new-api or one-api panel with no
// logo of its own: name is what it, or its domain, is called.
type plainPanel struct{ name string }

func (p *plainPanel) Error() string { return "the site has no icon of its own" }

// siteFavicon tries each site in turn; check vets a picture's URL before it
// is fetched (iconURL; tests pass one that lets a local server through).
func siteFavicon(ctx context.Context, c *http.Client, sites []string, check func(string) (string, error)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var last error
	for _, site := range sites {
		panel, logo, sysName := statusLogo(ctx, c, site)
		var cands []string
		if !panel {
			cands = append(pageIcons(ctx, c, site), site+"/favicon.ico")
		} else {
			// the logo it names, then one its page was given by hand: never
			// the panel's own, which every such site has
			if logo != "" {
				cands = append(cands, logo)
			}
			for _, cand := range pageIcons(ctx, c, site) {
				if p := strings.TrimPrefix(cand, site); p != "/favicon.ico" && p != "/logo.png" {
					cands = append(cands, cand)
				}
			}
		}
		for _, cand := range cands {
			if data, ok := strings.CutPrefix(cand, "data:"); ok {
				if b := dataURI(data); b != nil {
					if icon, err := StoreIcon(shrinkIcon(b)); err == nil {
						return icon, nil
					}
				}
				continue
			}
			u, err := check(cand)
			if err != nil {
				last = err
				continue
			}
			icon, err := fetchIcon(ctx, c, u)
			if err == nil {
				return icon, nil
			}
			last = err
		}
		if panel {
			// the panel's own icon would look like every other relay's
			return "", &plainPanel{cmp.Or(panelName(sysName), siteLabel(site))}
		}
		if ctx.Err() != nil {
			break
		}
	}
	if last == nil {
		last = errors.New("no icon found")
	}
	return "", errorf("couldn't find the site's icon (%s): %v", strings.Join(sites, ", "), last)
}

// statusLogo asks site's /api/status, where a new-api or one-api panel
// keeps its name and logo: panel is whether it answered as one, logo the
// picture's URL (or data: URI) when it has one of its own.
func statusLogo(ctx context.Context, c *http.Client, site string) (panel bool, logo, name string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+"/api/status", nil)
	if err != nil {
		return false, "", ""
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", iconUA)
	res, err := c.Do(req)
	if err != nil {
		return false, "", ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, "", ""
	}
	var st struct {
		Success bool
		Data    struct {
			SystemName *string `json:"system_name"`
			Logo       string
		}
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&st) != nil || !st.Success || st.Data.SystemName == nil {
		return false, "", ""
	}
	logo = strings.TrimSpace(st.Data.Logo)
	if logo != "" && !strings.HasPrefix(logo, "data:") {
		ref, err := url.Parse(logo)
		if err != nil {
			logo = ""
		} else {
			logo = res.Request.URL.ResolveReference(ref).String()
		}
	}
	return true, logo, *st.Data.SystemName
}

// panelName is a panel's own name, unless it is still the panel's default.
func panelName(s string) string {
	s = strings.TrimSpace(s)
	switch strings.ToLower(strings.ReplaceAll(s, " ", "")) {
	case "newapi", "oneapi":
		return ""
	}
	return s
}

// siteLabel is the name a site's domain gives it: relay for api.relay.com.
func siteLabel(site string) string {
	u, err := url.Parse(site)
	if err != nil {
		return "?"
	}
	labels := strings.Split(u.Hostname(), ".")
	if len(labels) >= 2 {
		return labels[len(labels)-2]
	}
	return labels[0]
}

// letterIcon keeps a tile with name's first letters on it, its colour
// picked by the name, so providers with no picture of their own still look
// apart: one character for a CJK name, else the first letters of its first
// two words, or of its one word.
func letterIcon(name string) (string, error) {
	words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		words = []string{"?"}
	}
	first := []rune(words[0])
	var mark string
	switch {
	case unicode.In(first[0], unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
		mark = string(first[0])
	case len(words) > 1:
		mark = strings.ToUpper(string(first[0]) + string([]rune(words[1])[0]))
	case len(first) > 1:
		mark = strings.ToUpper(string(first[0])) + strings.ToLower(string(first[1]))
	default:
		mark = strings.ToUpper(string(first[0]))
	}
	size := 26
	if utf8.RuneCountInString(mark) == 1 {
		size = 32
	}
	h := fnv.New32a()
	h.Write([]byte(name))
	var text strings.Builder
	xml.EscapeText(&text, []byte(mark))
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">`+
		`<rect width="64" height="64" rx="14" fill="hsl(%d,52%%,46%%)"/>`+
		`<text x="32" y="32" dy=".35em" text-anchor="middle" font-family="-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif" font-size="%d" font-weight="600" fill="#fff">%s</text></svg>`,
		h.Sum32()%360, size, text.String())
	return StoreIcon([]byte(svg))
}

// iconUA names magpie to the sites icons are fetched from: some (deepseek.com)
// turn Go's own User-Agent away with a 429.
const iconUA = "magpie"

var (
	linkTag = lazyre.New(`(?is)<link\b[^>]*>`)
	// an attribute after a space: data-base-href is not href (github.com's
	// SVG icon names one after its href)
	tagAttr   = lazyre.New(`(?is)\s(rel|href|sizes|type)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	headDone  = lazyre.New(`(?i)</head>|<body\b`)
	comment   = lazyre.New(`(?s)<!--.*?-->`)
	iconSize  = lazyre.New(`(?i)\b(\d{1,4})x(\d{1,4})\b`)
	nameSized = lazyre.New(`(?i)(\d{2,4})x(\d{2,4})\.[a-z]+$`)
)

// The home page is read up to pageMax bytes and for at most pageWait: a
// site whose page never ends, or comes a byte at a time, still leaves time
// for its /favicon.ico and the domains above it. A var so a test can
// shorten the wait.
const pageMax = 512 << 10

var pageWait = 10 * time.Second

// wantSide is the size, in pixels, a site's picture is wanted at: the window
// draws an icon at 20 to 64 points and a bigger picture is sent scaled
// down (iconSide), so the smallest at least this big is sharpest for its
// weight, and a smaller one is blurred up to it.
const wantSide = 64

// iconLink is one picture a page names as its icon.
type iconLink struct {
	href string
	body bool // named after the page's <head>
	svg  bool
	side int // its size, when the page or its file name says; 0 when not
}

// pageIcons are the pictures a site's home page names as its icon, the
// likeliest to look good first (gaubeebangeel on X): those in its <head>
// before any named later; among them an SVG, then by size (sideRank), then
// any whose size neither the page nor its file name says, in page order. An
// apple-touch-icon with no sizes is 180px, as Apple has it.
func pageIcons(ctx context.Context, c *http.Client, site string) []string {
	ctx, cancel := context.WithTimeout(ctx, pageWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+"/", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", iconUA)
	res, err := c.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	// what arrived before the wait ran out is still read
	b, _ := io.ReadAll(io.LimitReader(res.Body, pageMax))
	html := comment.ReplaceAllString(string(b), "")
	head := len(html)
	if i := headDone.FindStringIndex(html); i != nil {
		head = i[0]
	}
	var links []iconLink
	for _, at := range linkTag.FindAllStringIndex(html, -1) {
		tag := html[at[0]:at[1]]
		attrs := map[string]string{}
		for _, m := range tagAttr.FindAllStringSubmatch(tag, -1) {
			attrs[strings.ToLower(m[1])] = m[2] + m[3] + m[4]
		}
		rel := strings.Fields(strings.ToLower(attrs["rel"]))
		href := strings.TrimSpace(attrs["href"])
		if href == "" {
			continue
		}
		isIcon, isTouch := false, false
		for _, r := range rel {
			switch r {
			case "icon":
				isIcon = true
			case "apple-touch-icon", "apple-touch-icon-precomposed":
				isTouch = true
			}
		}
		if !isIcon && !isTouch {
			continue
		}
		if !strings.HasPrefix(href, "data:") {
			ref, err := url.Parse(href)
			if err != nil {
				continue
			}
			href = res.Request.URL.ResolveReference(ref).String()
		}
		l := iconLink{href: href, body: at[0] >= head}
		path := strings.ToLower(strings.SplitN(strings.SplitN(href, "?", 2)[0], "#", 2)[0])
		switch typ := strings.ToLower(strings.TrimSpace(attrs["type"])); {
		case typ == "image/svg+xml", strings.HasPrefix(path, "data:image/svg+xml"),
			!strings.HasPrefix(path, "data:") && strings.HasSuffix(path, ".svg"):
			l.svg = true
		}
		l.side = nearestSide(attrs["sizes"])
		if l.side == 0 && !strings.HasPrefix(path, "data:") {
			if m := nameSized.FindStringSubmatch(path); m != nil && m[1] == m[2] {
				l.side, _ = strconv.Atoi(m[1])
			}
		}
		if l.side == 0 && isTouch && !isIcon {
			l.side = 180
		}
		links = append(links, l)
	}
	slices.SortStableFunc(links, func(a, b iconLink) int {
		if a.body != b.body {
			return boolCmp(a.body, b.body)
		}
		if a.svg != b.svg {
			return boolCmp(b.svg, a.svg)
		}
		if (a.side == 0) != (b.side == 0) {
			return boolCmp(a.side == 0, b.side == 0)
		}
		return cmp.Compare(sideRank(a.side), sideRank(b.side))
	})
	out := make([]string, 0, len(links))
	for _, l := range links {
		if !slices.Contains(out, l.href) {
			out = append(out, l.href)
		}
	}
	return out
}

// nearestSide is the best size a sizes attribute names (by sideRank), 0
// when it names none ("any", or nothing).
func nearestSide(sizes string) int {
	best := 0
	for _, m := range iconSize.FindAllStringSubmatch(sizes, -1) {
		w, _ := strconv.Atoi(m[1])
		h, _ := strconv.Atoi(m[2])
		if side := max(w, h); side > 0 && (best == 0 || sideRank(side) < sideRank(best)) {
			best = side
		}
	}
	return best
}

// sideRank orders a picture's sizes best first: the smallest at least
// wantSide, then the smaller ones, largest first.
func sideRank(side int) int {
	if side >= wantSide {
		return side
	}
	return 1<<20 - side
}

// boolCmp orders false before true.
func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// dataURI decodes what follows "data:" in a data URI, nil when it isn't one.
func dataURI(s string) []byte {
	meta, data, ok := strings.Cut(s, ",")
	if !ok {
		return nil
	}
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil
		}
		return b
	}
	d, err := url.PathUnescape(data)
	if err != nil {
		return nil
	}
	return []byte(d)
}
