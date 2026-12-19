package contracts

import (
	"encoding/xml"
	"fmt"
)

type ProjectBriefUpdate struct {
	Revision int    `json:"revision"`
	Brief    string `json:"brief"`
}

type projectBriefXML struct {
	XMLName  xml.Name
	Revision int    `xml:"rev,attr"`
	Brief    string `xml:",cdata"`
}

func encodeProjectBrief(tag string, revision int, brief string) (string, error) {
	encoded, err := xml.Marshal(projectBriefXML{XMLName: xml.Name{Local: tag}, Revision: revision, Brief: "\n" + brief + "\n"})
	if err != nil {
		return "", fmt.Errorf("encode %s: %w", tag, err)
	}
	return string(encoded), nil
}

func ProjectBriefXML(revision int, brief string) (string, error) {
	return encodeProjectBrief("project_brief", revision, brief)
}

func (u *ProjectBriefUpdate) XML() (string, error) {
	encoded, err := encodeProjectBrief("project_brief_update", u.Revision, u.Brief)
	if err != nil {
		return "", err
	}
	return encoded + "\nThis note comes from the harness, not the user, and needs no reply. It replaces the <project_brief> in the system prompt and any earlier <project_brief_update> with a lower rev.", nil
}
