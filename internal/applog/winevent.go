package applog

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Windows' Application log keeps the end of a process that crashed
// outside Go's code ("Application Error", event 1000: the exception and
// the module it was in) and of one ended while it didn't answer
// ("Application Hang", 1002). Neither leaves anything in app.log: the
// first never reaches Go's handler (a thread WebView2 or a driver made),
// the second is ended by Windows.

// winEvent is an event as wevtutil writes it in XML.
type winEvent struct {
	Provider struct {
		Name string `xml:"Name,attr"`
	} `xml:"System>Provider"`
	ID   int `xml:"System>EventID"`
	Data []struct {
		Name  string `xml:"Name,attr"`
		Value string `xml:",chardata"`
	} `xml:"EventData>Data"`
}

// field is the event's data named name, or else its index'th, as older
// Windows writes them unnamed.
func (e winEvent) field(name string, index int) string {
	for _, d := range e.Data {
		if d.Name == name {
			return strings.TrimSpace(d.Value)
		}
	}
	if index < len(e.Data) && e.Data[index].Name == "" {
		return strings.TrimSpace(e.Data[index].Value)
	}
	return ""
}

// hexPID reads a pid as the events write it, in hex with or without 0x.
func hexPID(s string) int {
	n, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(s), "0x"), 16, 32)
	if err != nil {
		return -1
	}
	return int(n)
}

// eventsOf is what Windows recorded of pid's end in xml, wevtutil's
// events one after another, "" when nothing.
func eventsOf(r io.Reader, pid int) string {
	d := xml.NewDecoder(r)
	for {
		var e winEvent
		err := d.Decode(&e)
		if errors.Is(err, io.EOF) {
			return ""
		}
		if err != nil {
			return ""
		}
		switch {
		case e.Provider.Name == "Application Error" && e.ID == 1000 && hexPID(e.field("ProcessId", 8)) == pid:
			code := strings.TrimPrefix(strings.ToLower(e.field("ExceptionCode", 6)), "0x")
			mod := e.field("ModuleName", 3)
			if v := e.field("ModuleVersion", 4); v != "" {
				mod += " " + v
			}
			return fmt.Sprintf("Windows recorded a crash: exception 0x%s in %s, at offset %s (Application Error)", code, mod, e.field("FaultingOffset", 7))
		case e.Provider.Name == "Application Hang" && e.ID == 1002 && hexPID(e.field("ProcessId", 2)) == pid:
			return "Windows recorded that it stopped responding and was ended (Application Hang)"
		}
	}
}
