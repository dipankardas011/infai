package memory

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

func (r Result) MemoryRecall() *contracts.MemoryRecall {
	if len(r.Hits) == 0 {
		return nil
	}
	recall := &contracts.MemoryRecall{Memories: make([]contracts.RecalledMemory, 0, len(r.Hits)), More: r.More}
	for _, h := range r.Hits {
		recall.Memories = append(recall.Memories, contracts.RecalledMemory{
			ID:            h.Memory.ID,
			Scope:         scopeLabel(h),
			Matched:       h.Matched,
			GeneralizedBy: h.Via,
			Title:         h.Memory.Title,
			Description:   h.Memory.Description,
			Condition:     h.Memory.Condition,
			Exception:     h.Memory.Exception,
		})
	}
	return recall
}

func scopeLabel(h Hit) string {
	switch {
	case h.OtherProject:
		return "other-project"
	case h.Memory.ProjectID == uuid.Nil:
		return "shared"
	}
	return "project"
}

type Inspect struct {
	Memory  store.Memory
	InBrief bool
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

type linksXML struct {
	Links []linkXML `xml:"link"`
}

type linkXML struct {
	XMLName xml.Name
	ID      string `xml:"id,attr"`
	Title   string `xml:",chardata"`
}

func (i Inspect) XML() (string, error) {
	out, err := xml.Marshal(i.view())
	if err != nil {
		return "", fmt.Errorf("memory inspect: render xml: %w", err)
	}
	return string(out), nil
}

func (i Inspect) view() *inspectXML {
	view := &inspectXML{
		ID:          i.Memory.ID.String(),
		Scope:       store.ScopeName(i.Memory.ProjectID),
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
	return view
}

func MemoryLinks(memories *store.MemoryStore, id, project uuid.UUID) (links []Link, inBrief bool) {
	linkOrder := map[string]int{"generalizes": 0, "generalized_by": 1}

	addEdge := func(relation string, other uuid.UUID) {
		link := Link{Relation: relation, ID: other}
		if m, ok := memories.GetMemory(other); ok {
			link.Title = m.Title
		}
		links = append(links, link)
	}

	for _, edge := range memories.OutgoingLinks(id) {
		if edge.Type == store.EdgeGeneralizes {
			addEdge("generalizes", edge.To)
		}
	}

	for _, edge := range memories.IncomingLinks(id) {
		switch edge.Type {
		case store.EdgeGeneralizes:
			addEdge("generalized_by", edge.From)
		case store.EdgeBriefSource:
			inBrief = inBrief || edge.From == project
		}
	}

	slices.SortStableFunc(links, func(a, b Link) int {
		if c := linkOrder[a.Relation] - linkOrder[b.Relation]; c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return links, inBrief
}
