package catalog

import "encoding/json"

// v2Costs reads the v2 models' costs: 5,700 of them, 680 of a kind. Each
// kind is read once, straight into its parts; what isn't plainly those is
// left to v2Cost.UnmarshalJSON.
type v2Costs struct {
	held *shared
	made map[string]*v2Cost
	// whens are what overrides hold over, written alike by most
	whens map[string]map[string]json.RawMessage
	// floats are the prices, pointed into: they go when the load is done
	floats []float64
}

func newV2Costs(held *shared) *v2Costs {
	return &v2Costs{held: held, made: map[string]*v2Cost{}, whens: map[string]map[string]json.RawMessage{}}
}

// read reads the next value of d as a cost, or a null as none.
func (c *v2Costs) read(d *jsonPieces) *v2Cost {
	if d.null() {
		return nil
	}
	raw := d.raw()
	if d.bad {
		return nil
	}
	if v, ok := c.made[string(raw)]; ok {
		return v
	}
	v := new(v2Cost)
	f := jsonPieces{buf: raw, w: len(raw), from: -1, eof: true, key: d.key}
	if raw[0] == '{' {
		c.cost(&f, v)
	} else {
		f.bad = true
	}
	d.key = f.key
	if f.bad {
		*v = v2Cost{}
		if json.Unmarshal(raw, v) != nil {
			d.bad = true
		}
	}
	c.made[string(raw)] = v
	return v
}

func (c *v2Costs) cost(d *jsonPieces, v *v2Cost) {
	d.object(func(key []byte) {
		k := c.held.bytes(key)
		if _, ok := v.all[k]; ok {
			d.bad = true // the last one given counts, even one passed over
			return
		}
		// multipliers (batch, a service tier) are a list: passed over
		if d.peek() == '[' {
			d.skip(0)
			return
		}
		var io v2IO
		var seen uint32
		d.object(func(key []byte) {
			switch string(key) {
			case "input":
				d.once(&seen, 1<<0)
				io.Input = c.part(d)
			case "output":
				d.once(&seen, 1<<1)
				io.Output = c.part(d)
			default:
				d.passed(key)
			}
		})
		if io.Input == nil && io.Output == nil {
			return
		}
		if v.all == nil {
			v.all = map[string]v2IO{}
		}
		v.all[k] = io
	})
	if t, ok := v.all["text"]; ok {
		v.Text = &t
	}
}

func (c *v2Costs) part(d *jsonPieces) *v2Part {
	if d.null() {
		return nil
	}
	p := new(v2Part)
	var seen uint32
	d.object(func(key []byte) {
		switch string(key) {
		case "price":
			d.once(&seen, 1<<0)
			p.Price = c.float(d)
		case "unit":
			d.once(&seen, 1<<1)
			if !d.null() {
				p.Unit = c.held.bytes(d.text())
			}
		case "cache":
			d.once(&seen, 1<<2)
			p.Cache = c.cache(d)
		case "overrides":
			d.once(&seen, 1<<3)
			c.overrides(d, p)
		default:
			d.passed(key)
		}
	})
	return p
}

func (c *v2Costs) overrides(d *jsonPieces, p *v2Part) {
	if d.null() {
		return
	}
	d.take('[')
	p.Overrides = []v2Override{}
	if d.peek() == ']' {
		d.r++
		return
	}
	for !d.bad {
		var o v2Override
		var seen uint32
		d.object(func(key []byte) {
			switch string(key) {
			case "when":
				d.once(&seen, 1<<0)
				o.When = c.when(d)
			case "price":
				d.once(&seen, 1<<1)
				o.Price = c.float(d)
			case "cache":
				d.once(&seen, 1<<2)
				o.Cache = c.cache(d)
			default:
				d.passed(key)
			}
		})
		p.Overrides = append(p.Overrides, o)
		if d.peek() == ']' {
			d.r++
			return
		}
		d.take(',')
	}
}

func (c *v2Costs) when(d *jsonPieces) map[string]json.RawMessage {
	raw := d.raw()
	if d.bad {
		return nil
	}
	w, ok := c.whens[string(raw)]
	if !ok {
		if json.Unmarshal(raw, &w) != nil {
			d.bad = true
			return nil
		}
		c.whens[string(raw)] = w
	}
	return w
}

func (c *v2Costs) cache(d *jsonPieces) *v2Cache {
	if d.null() {
		return nil
	}
	v := new(v2Cache)
	var seen uint32
	d.object(func(key []byte) {
		switch string(key) {
		case "read":
			d.once(&seen, 1<<0)
			v.Read = c.float(d)
		case "write":
			d.once(&seen, 1<<1)
			if b := d.peek(); b == '-' || '0' <= b && b <= '9' {
				v.Write.price = c.float(d)
			} else if raw := d.raw(); !d.bad {
				d.bad = v.Write.UnmarshalJSON(raw) != nil
			}
		default:
			d.passed(key)
		}
	})
	return v
}

// float reads a number, or a null as none.
func (c *v2Costs) float(d *jsonPieces) *float64 {
	if d.null() {
		return nil
	}
	if len(c.floats) == cap(c.floats) {
		c.floats = make([]float64, 0, 256)
	}
	c.floats = append(c.floats, 0)
	v := &c.floats[len(c.floats)-1]
	d.float(v)
	return v
}
