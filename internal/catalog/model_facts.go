package catalog

// modelFacts is what is known of a model by its bare id, whoever serves it,
// as most of the providers serving it give it (count). Each is zero where
// it isn't known. They were eleven maps by the bare id, about 1.2 MB with a
// real catalog.
type modelFacts struct {
	window, output int
	// where in the load's tables each is
	name, date, inputs, efforts uint32
	is                          factBits
}

type factBits uint8

const (
	factImages factBits = 1 << iota
	factMute
	factThinks
	factListed
	factCanonical
)

func (c *loadedCatalog) factsOf(b string) modelFacts {
	if i, ok := c.at[b]; ok {
		return c.facts[i]
	}
	return modelFacts{}
}

// is is whether the bare id b has the bit f.
func (c *loadedCatalog) is(b string, f factBits) bool { return c.factsOf(b).is&f != 0 }

// said is is, as lookup and found ask it: what has the bit is known.
func (c *loadedCatalog) said(b string, f factBits) (bool, bool) {
	is := c.is(b, f)
	return is, is
}

// images is whether most of the providers serving the model of the bare id
// b say it takes images (a few mislabel a text model). As the rest here, it
// is asked through lookup or found, and says whether it knows.
func (c *loadedCatalog) images(b string) (bool, bool) { return c.said(b, factImages) }

// mute is whether most of the providers serving the model say it takes no
// text or gives none, as a speech, transcription or image model does
// (Chats).
func (c *loadedCatalog) mute(b string) bool {
	return c.is(b, factMute)
}

// thinks is whether most of the providers serving the model say it reasons,
// levels or not.
func (c *loadedCatalog) thinks(b string) (bool, bool) { return c.said(b, factThinks) }

// listed is whether models.dev lists a model of the bare id b, whatever it
// says of it: an id listed is never taken for another (renamed).
func (c *loadedCatalog) listed(b string) (bool, bool) { return c.said(b, factListed) }

func (c *loadedCatalog) isListed(b string) bool {
	return c.is(b, factListed)
}

// canonical is whether models.dev says an entry is the model of the bare id
// b (canonical_model_id, #1520): DeepSeek's deepseek-flash is
// deepseek/deepseek-v4.1-flash, the id WorkBuddy and the relays serve it
// under, which no catalog lists by it. One is a model as a listed one is,
// so it is never taken for another either (renamed).
func (c *loadedCatalog) canonical(b string) bool {
	return c.is(b, factCanonical)
}

// inputs is what the model takes, as most of the providers serving it list
// it: Gemini's audio, video and pdf beside text and images, with the audio
// and video its maker's lab file lists (labMedia).
func (c *loadedCatalog) inputs(b string) ([]string, bool) {
	i := c.factsOf(b).inputs
	if i == 0 {
		return nil, false
	}
	return c.t.lists[i], true
}

// efforts is the model's reasoning levels, as most of the providers that
// give any for it give them.
func (c *loadedCatalog) efforts(b string) ([]string, bool) {
	i := c.factsOf(b).efforts
	if i == 0 {
		return nil, false
	}
	return c.t.lists[i], true
}

// windows is the model's context window, as most of the providers serving
// it give it.
func (c *loadedCatalog) windows(b string) (int, bool) {
	w := c.factsOf(b).window
	return w, w > 0
}

// outputs is the most tokens a reply of the model's may hold, likewise.
func (c *loadedCatalog) outputs(b string) (int, bool) {
	o := c.factsOf(b).output
	return o, o > 0
}

// names is the model's name, as most of the providers serving it give it.
func (c *loadedCatalog) names(b string) (string, bool) {
	i := c.factsOf(b).name
	if i == 0 {
		return "", false
	}
	return c.t.strs[i], true
}

// dates is the model's release date (YYYY-MM-DD), as most of the providers
// serving it give it (ReleasedOf).
func (c *loadedCatalog) dates(b string) (string, bool) {
	i := c.factsOf(b).date
	if i == 0 {
		return "", false
	}
	return c.t.strs[i], true
}
