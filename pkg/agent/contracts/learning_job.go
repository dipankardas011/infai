package contracts

import (
	"encoding/xml"
	"fmt"
)

// LearningJob is the first message of an experience_loop session: the
// reported experience, what memory already holds that looks like it, and the
// project brief.
type LearningJob struct {
	Report  LearnFromExperienceArgs `json:"report"`
	Similar []MemoryHit             `json:"similar,omitempty"`
	Brief   *ProjectBriefUpdate     `json:"brief,omitempty"`
}

type learningJobXML struct {
	XMLName          xml.Name           `xml:"learning_job"`
	Kind             LearningKind       `xml:"kind"`
	Observed         string             `xml:"observed"`
	Context          string             `xml:"context"`
	WhyItMatters     string             `xml:"why_it_matters"`
	PrincipleHint    string             `xml:"principle_hint,omitempty"`
	AppliesTo        LearningAppliesTo  `xml:"applies_to,omitempty"`
	RelatedMemoryIDs []string           `xml:"related_memory_ids>id,omitempty"`
	Similar          []similarMemoryXML `xml:"similar_memories>memory"`
	Brief            *projectBriefXML   `xml:"project_brief"`
}

type similarMemoryXML struct {
	ID    string `xml:"id,attr"`
	Title string `xml:"title,attr"`
	Scope string `xml:"scope,attr"`
}

func (j *LearningJob) XML() (string, error) {
	report := j.Report
	view := learningJobXML{
		Kind:          report.Kind,
		Observed:      report.Observed,
		Context:       report.Context,
		WhyItMatters:  report.WhyItMatters,
		PrincipleHint: report.PrincipleHint,
		AppliesTo:     report.AppliesTo,
	}
	for _, id := range report.RelatedMemoryIDs {
		view.RelatedMemoryIDs = append(view.RelatedMemoryIDs, id.String())
	}
	for _, hit := range j.Similar {
		view.Similar = append(view.Similar, similarMemoryXML{ID: hit.ID.String(), Title: hit.Title, Scope: hit.Scope})
	}
	if j.Brief != nil {
		view.Brief = &projectBriefXML{XMLName: xml.Name{Local: "project_brief"}, Revision: j.Brief.Revision, Brief: "\n" + j.Brief.Brief + "\n"}
	}
	out, err := xml.Marshal(view)
	if err != nil {
		return "", fmt.Errorf("encode learning job: %w", err)
	}
	return string(out), nil
}
