package memory

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

type Inspect struct {
	Memory  store.Memory
	InBrief bool // the asking session's project brief cites it
	Links   []Link
}

type Link struct {
	Relation string
	ID       uuid.UUID
	Title    string
}

type inspectXML struct {
	XMLName     xml.Name  `xml:"memory_inspect"`
	ID          string    `xml:"id,attr"`
	Scope       string    `xml:"scope,attr"`
	InBrief     bool      `xml:"in_brief,attr,omitempty"`
	Title       string    `xml:"title,attr"`
	Description string    `xml:"description"`
	Condition   string    `xml:"condition"`
	Exception   string    `xml:"exception,omitempty"`
	Triggers    string    `xml:"triggers,omitempty"`
	Tags        string    `xml:"tags,omitempty"`
	Body        string    `xml:"body,omitempty"`
	Links       *linksXML `xml:"links"`
}

// A pointer, because encoding/xml writes an empty "links>link" wrapper even
// with omitempty.
type linksXML struct {
	Links []linkXML `xml:"link"`
}

// XMLName carries the relation, so each link reads as <broader>, <narrower> or
// <related>.
type linkXML struct {
	XMLName xml.Name
	ID      string `xml:"id,attr"`
	Title   string `xml:",chardata"`
}

func (i Inspect) XML() (string, error) {
	view := inspectXML{
		ID:          i.Memory.ID.String(),
		Scope:       string(i.Memory.Scope),
		InBrief:     i.InBrief,
		Title:       i.Memory.Title,
		Description: i.Memory.Description,
		Condition:   i.Memory.Condition,
		Exception:   i.Memory.Exception,
		Triggers:    strings.Join(i.Memory.Triggers, ", "),
		Tags:        strings.Join(i.Memory.Tags, ", "),
		Body:        i.Memory.Body,
	}
	if len(i.Links) > 0 {
		view.Links = &linksXML{}
		for _, l := range i.Links {
			view.Links.Links = append(view.Links.Links, linkXML{XMLName: xml.Name{Local: l.Relation}, ID: l.ID.String(), Title: l.Title})
		}
	}
	out, err := xml.Marshal(view)
	if err != nil {
		return "", fmt.Errorf("memory inspect: render xml: %w", err)
	}
	return string(out), nil
}
