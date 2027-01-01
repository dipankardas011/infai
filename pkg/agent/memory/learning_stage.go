package memory

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

type Stager struct {
	draft       Draft
	impacts     []contracts.Impact
	corrections int // By human
	concluded   bool
	outcome     string
}

type Draft struct {
	Experience           *store.Experience             `json:"experience,omitempty"`
	AddedMemories        []store.Memory                `json:"added_memories,omitempty"`
	UpdatedMemories      []store.Memory                `json:"updated_memories,omitempty"`
	DeletedMemories      []contracts.DeletedMemory     `json:"deleted_memories,omitempty"`
	DeletedExperiences   []contracts.DeletedExperience `json:"deleted_experiences,omitempty"`
	UpdatedProjectBriefs []contracts.ProjectBriefEdit  `json:"updated_project_briefs,omitempty"`
	Links                map[uuid.UUID]store.LinkSet   `json:"links,omitempty"`
}

type LearningRequest struct {
	ToolCall    contracts.ToolCall `json:"tool_call"`
	Draft       Draft              `json:"draft"`
	Corrections int                `json:"corrections"`
}

type LearningResult struct {
	Err     string             `json:"error,omitempty"`
	Output  string             `json:"output,omitempty"`
	Draft   Draft              `json:"draft"`
	Impacts []contracts.Impact `json:"impacts,omitempty"`
	Outcome string             `json:"outcome,omitempty"`
}

type DraftEditor struct {
	store   *store.MemoryStore
	indexes *Indexes
	project uuid.UUID
	draft   Draft
	outcome string
}

var errJobConcluded = errors.New("the learning job is concluded; reply in one sentence and stop")

func NewExperienceLoopStager() *Stager {
	return &Stager{}
}

func (s *Stager) Concluded() bool {
	return s.concluded
}

func (s *Stager) Outcome() string {
	return s.outcome
}

func (s *Stager) AddCorrection() {
	s.corrections++
}

func (s *Stager) Clear() error {
	if s.concluded {
		return errJobConcluded
	}
	s.draft, s.impacts = Draft{}, nil
	return nil
}

func (s *Stager) Staged() contracts.StagedResponse {
	response := contracts.StagedResponse{
		Experience:           experienceView(s.draft.Experience),
		DeletedMemories:      slices.Clone(s.draft.DeletedMemories),
		DeletedExperiences:   slices.Clone(s.draft.DeletedExperiences),
		UpdatedProjectBriefs: slices.Clone(s.draft.UpdatedProjectBriefs),
		Impacts:              slices.Clone(s.impacts),
	}
	for _, memory := range s.draft.AddedMemories {
		response.AddedMemories = append(response.AddedMemories, memoryView(memory))
	}
	for _, memory := range s.draft.UpdatedMemories {
		response.UpdatedMemories = append(response.UpdatedMemories, memoryView(memory))
	}
	return response
}

func (s *Stager) Request(tc contracts.ToolCall) (LearningRequest, error) {
	if s.concluded {
		return LearningRequest{}, errJobConcluded
	}
	if tc.Function.Name == contracts.ConcludeLearningsTool && !experienceCited(s.draft) {
		return LearningRequest{}, fmt.Errorf("the staged experience %s is cited by no memory: pass its id as experience_id to add_memory or update_memory, or delete the experience", s.draft.Experience.ID)
	}
	return LearningRequest{ToolCall: tc, Draft: s.draft, Corrections: s.corrections}, nil
}

func (s *Stager) Record(result LearningResult) {
	s.draft, s.impacts = result.Draft, result.Impacts
	if result.Outcome != "" {
		s.concluded, s.outcome = true, result.Outcome
	}
}

func NewDraftEditor(memoryStore *store.MemoryStore, indexes *Indexes, project uuid.UUID, draft Draft) *DraftEditor {
	if draft.Links == nil {
		draft.Links = map[uuid.UUID]store.LinkSet{}
	}
	return &DraftEditor{store: memoryStore, indexes: indexes, project: project, draft: draft}
}

func (d *DraftEditor) Draft() Draft {
	return d.draft
}

func (d *DraftEditor) Outcome() string {
	return d.outcome
}

func (d *DraftEditor) SearchMemories(args contracts.SearchMemoriesArgs) (contracts.SearchMemoriesResponse, error) {
	recalled := d.indexes.SearchMemories(Query{Text: args.Query, Reach: EveryProjectSame, Limit: searchLimit(args.Limit)})
	response := contracts.SearchMemoriesResponse{More: recalled.More}

	for _, hit := range recalled.Hits {
		response.Hits = append(response.Hits, contracts.MemoryHit{
			ID: hit.Memory.ID, Title: hit.Memory.Title, Scope: store.ScopeName(hit.Memory.ProjectID),
			Description: hit.Memory.Description, Condition: hit.Memory.Condition, Exception: hit.Memory.Exception,
			Matched: hit.Matched,
		})
	}
	return response, nil
}

func (d *DraftEditor) SearchExperiences(args contracts.SearchExperiencesArgs) (contracts.SearchExperiencesResponse, error) {
	found := d.indexes.SearchExperiences(args.Query, searchLimit(args.Limit))
	response := contracts.SearchExperiencesResponse{More: found.More}

	for _, hit := range found.Hits {
		meta, ok := d.store.Experience(hit.ID)
		if !ok {
			continue
		}
		response.Hits = append(response.Hits, contracts.ExperienceHit{
			ID: hit.ID, Summary: meta.Summary, Matched: hit.Matched,
		})
	}
	return response, nil
}

func (d *DraftEditor) GetMemory(args contracts.IDArgs) (contracts.MemoryResponse, error) {
	memory, ok := draftMemory(d.draft, args.ID)
	if !ok {
		var err error
		memory, err = d.store.RetrieveMemory(args.ID)
		if err != nil {
			return contracts.MemoryResponse{}, err
		}
	}
	view := memoryView(memory)
	addLink := func(kind string, id uuid.UUID) {
		link := contracts.MemoryLink{Kind: kind, ID: id}
		if linked, ok := d.memoryByID(id); ok {
			link.Title = linked.Title
		}
		view.Links = append(view.Links, link)
	}

	for to, edgeType := range d.outgoingLinks(args.ID) {
		switch edgeType {
		case store.EdgeGeneralizes:
			addLink("generalizes", to)
		case store.EdgeEvidencedBy:
			view.Evidence = append(view.Evidence, to)
		}
	}

	for from, edgeType := range d.incomingLinks(args.ID) {
		if DoesDraftDeletesSpecificMemory(d.draft, from) {
			continue
		}
		switch edgeType {
		case store.EdgeGeneralizes:
			addLink("generalized_by", from)
		case store.EdgeBriefSource:
			if from == d.project {
				view.InBrief = true
			}
		}
	}

	slices.SortFunc(view.Evidence, compareUUID)
	order := map[string]int{"generalizes": 0, "generalized_by": 1}
	slices.SortStableFunc(view.Links, func(a, b contracts.MemoryLink) int {
		if c := order[a.Kind] - order[b.Kind]; c != 0 {
			return c
		}
		return compareUUID(a.ID, b.ID)
	})
	return contracts.MemoryResponse{Memory: &view}, nil
}

func (d *DraftEditor) InfoExperience(args contracts.IDArgs) (contracts.ExperienceResponse, error) {
	var experience store.Experience
	switch {
	case d.draft.Experience != nil && d.draft.Experience.ID == args.ID:
		experience = *d.draft.Experience
	default:
		var err error
		experience, err = d.store.RetrieveExperience(args.ID)
		if err != nil {
			return contracts.ExperienceResponse{}, err
		}
	}

	view := experienceView(&experience)
	incoming := d.incomingLinks(args.ID)
	for _, from := range slices.SortedFunc(maps.Keys(incoming), compareUUID) {
		if incoming[from] != store.EdgeEvidencedBy || DoesDraftDeletesSpecificMemory(d.draft, from) {
			continue
		}
		ref := contracts.MemoryRef{ID: from}
		if memory, ok := d.memoryByID(from); ok {
			ref.Title = memory.Title
		}
		view.CitedBy = append(view.CitedBy, ref)
	}
	return contracts.ExperienceResponse{Experience: view}, nil
}

func (d *DraftEditor) GetProjectBrief(args contracts.GetProjectBriefArgs) (contracts.ProjectBriefResponse, error) {
	project := args.ProjectID
	if project == uuid.Nil {
		project = d.project
	}
	return d.currentBrief(project)
}

func (d *DraftEditor) UpdateProjectBrief(args contracts.ProjectBriefEdit) (contracts.ProjectBriefResponse, error) {
	project := args.ProjectID
	if project == uuid.Nil {
		project = d.project
	}

	current, err := d.currentBrief(project)
	if err != nil {
		return contracts.ProjectBriefResponse{}, err
	}

	if args.Revision != current.Revision {
		return contracts.ProjectBriefResponse{}, fmt.Errorf("the brief of project %s is revision %d, and you were shown revision %d", project, current.Revision, args.Revision)
	}

	if err := d.checkMemoryIDs("sources", args.Sources); err != nil {
		return contracts.ProjectBriefResponse{}, err
	}
	for _, id := range args.Sources {
		source, _ := d.memoryByID(id)
		if source.ProjectID != project && source.ProjectID != uuid.Nil {
			return contracts.ProjectBriefResponse{}, fmt.Errorf("sources: memory %s belongs to project %s; the brief of project %s can cite only its own project's memories or shared ones", id, source.ProjectID, project)
		}
	}

	stored, err := d.store.ReadProjectBrief(project)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return contracts.ProjectBriefResponse{}, err
	}

	storeRevision := 0
	if err == nil {
		storeRevision = stored.Revision
	}

	if sameBrief(args, current) {
		current.Impacts = d.Impacts()
		return current, nil
	}

	edit := args
	edit.ProjectID = project
	edit.Revision = storeRevision + 1

	d.draft.UpdatedProjectBriefs = upsertProjectBrief(d.draft.UpdatedProjectBriefs, edit)

	links := store.LinkSet{}
	for _, id := range edit.Sources {
		links[id] = store.EdgeBriefSource
	}
	d.draft.Links[project] = links

	if err := d.check(); err != nil {
		return contracts.ProjectBriefResponse{}, err
	}

	return contracts.ProjectBriefResponse{
		ProjectID: project, Revision: edit.Revision,
		TLDR: edit.TLDR, Direction: edit.Direction, CurrentWork: edit.CurrentWork,
		Decisions: edit.Decisions, Architecture: edit.Architecture,
		Sources: edit.Sources, Impacts: d.Impacts(),
	}, nil
}

func (d *DraftEditor) AddMemory(args contracts.AddMemoryArgs) (contracts.MemoryResponse, error) {
	if err := d.checkMemoryIDs("generalizes", args.Generalizes); err != nil {
		return contracts.MemoryResponse{}, err
	}
	if err := d.checkExperienceID(args.ExperienceID); err != nil {
		return contracts.MemoryResponse{}, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return contracts.MemoryResponse{}, err
	}

	projectID, err := d.projectFor(args.Scope)
	if err != nil {
		return contracts.MemoryResponse{}, err
	}

	memory := store.Memory{
		MemoryMeta: store.MemoryMeta{
			ID: id, ProjectID: projectID, Title: args.Title, Description: args.Description,
			Condition: args.Condition, Exception: args.Exception, Triggers: args.Triggers, Tags: args.Tags,
		},
		Body: args.Body,
	}

	links := store.LinkSet{args.ExperienceID: store.EdgeEvidencedBy}
	for _, id := range args.Generalizes {
		links[id] = store.EdgeGeneralizes
	}
	d.draft.Links[id] = links

	d.draft.AddedMemories = append(d.draft.AddedMemories, memory)
	if err := d.check(); err != nil {
		return contracts.MemoryResponse{}, err
	}
	view := memoryView(memory)
	return contracts.MemoryResponse{Memory: &view, Impacts: d.Impacts()}, nil
}

func (d *DraftEditor) UpdateMemory(args contracts.UpdateMemoryArgs) (contracts.MemoryResponse, error) {
	if DoesDraftDeletesSpecificMemory(d.draft, args.ID) {
		return contracts.MemoryResponse{}, errors.New("update_memory: the memory is already staged for deletion")
	}

	base, inAdded, ok := stagedMemory(d.draft, args.ID)
	if !ok {
		var err error
		base, err = d.store.RetrieveMemory(args.ID)
		if err != nil {
			return contracts.MemoryResponse{}, err
		}
	}

	updated := base
	if args.Title != nil {
		updated.Title = *args.Title
	}

	if args.Description != nil {
		updated.Description = *args.Description
	}

	if args.Condition != nil {
		updated.Condition = *args.Condition
	}

	if args.Exception != nil {
		updated.Exception = *args.Exception
	}

	if args.Triggers != nil {
		updated.Triggers = *args.Triggers
	}

	if args.Tags != nil {
		updated.Tags = *args.Tags
	}

	if args.Body != nil {
		updated.Body = *args.Body
	}

	if args.MoveToSharedScope {
		updated.ProjectID = uuid.Nil
	}

	if args.Generalizes != nil {
		if err := d.checkMemoryIDs("generalizes", *args.Generalizes); err != nil {
			return contracts.MemoryResponse{}, err
		}
		if slices.Contains(*args.Generalizes, args.ID) {
			return contracts.MemoryResponse{}, errors.New("update_memory: generalizes cannot name the memory itself")
		}
		d.draft.Links[args.ID] = d.replaceGeneralizesLinks(args.ID, *args.Generalizes)
	}

	if len(args.AddExperienceIDs) > 0 || len(args.RemoveExperienceIDs) > 0 {
		if err := d.updateEvidence(args.ID, args.AddExperienceIDs, args.RemoveExperienceIDs); err != nil {
			return contracts.MemoryResponse{}, err
		}
	}

	if inAdded {
		d.draft.AddedMemories = upsertMemory(d.draft.AddedMemories, updated)
	} else {
		d.draft.UpdatedMemories = upsertMemory(d.draft.UpdatedMemories, updated)
	}

	if err := d.check(); err != nil {
		return contracts.MemoryResponse{}, err
	}
	view := memoryView(updated)
	return contracts.MemoryResponse{Memory: &view, Impacts: d.Impacts()}, nil
}

func (d *DraftEditor) DeleteMemory(args contracts.DeleteMemoryArgs) (contracts.MemoryResponse, error) {
	if DoesDraftDeletesSpecificMemory(d.draft, args.ID) {
		return contracts.MemoryResponse{}, fmt.Errorf("delete_memory: memory %s is already staged for deletion", args.ID)
	}

	if index := findMemory(d.draft.AddedMemories, args.ID); index != -1 {
		d.draft.AddedMemories = slices.Delete(d.draft.AddedMemories, index, index+1)
	} else {
		if _, err := d.store.RetrieveMemory(args.ID); err != nil {
			return contracts.MemoryResponse{}, err
		}
		d.draft.UpdatedMemories = removeMemoryAt(d.draft.UpdatedMemories, args.ID)
		d.draft.DeletedMemories = append(d.draft.DeletedMemories, contracts.DeletedMemory(args))
	}

	delete(d.draft.Links, args.ID)
	clearTargetLinks(&d.draft, args.ID)
	removeBriefSources(&d.draft, args.ID)
	if err := d.check(); err != nil {
		return contracts.MemoryResponse{}, err
	}
	return contracts.MemoryResponse{Impacts: d.Impacts()}, nil
}

func (d *DraftEditor) AddExperience(args contracts.AddExperienceArgs) (contracts.ExperienceResponse, error) {
	if d.draft.Experience != nil {
		return contracts.ExperienceResponse{}, errors.New("add_experience: this job already has an experience; delete it first to replace it")
	}

	id, err := uuid.NewV7()
	if err != nil {
		return contracts.ExperienceResponse{}, err
	}

	d.draft.Experience = &store.Experience{
		ExperienceMeta: store.ExperienceMeta{ID: id, Summary: args.Summary, Keywords: args.Keywords},
		WhatHappened:   args.WhatHappened,
		WhyItMatters:   args.WhyItMatters,
	}

	if err := d.check(); err != nil {
		return contracts.ExperienceResponse{}, err
	}
	return contracts.ExperienceResponse{Experience: experienceView(d.draft.Experience), Impacts: d.Impacts()}, nil
}

func (d *DraftEditor) DeleteExperience(args contracts.DeleteExperienceArgs) (contracts.ExperienceResponse, error) {
	if d.draft.Experience != nil && d.draft.Experience.ID == args.ID {
		d.draft.Experience = nil
	} else {
		if _, ok := d.store.Experience(args.ID); !ok {
			return contracts.ExperienceResponse{}, fmt.Errorf("no experience has id %s", args.ID)
		}
		for _, deleted := range d.draft.DeletedExperiences {
			if deleted.ID == args.ID {
				return contracts.ExperienceResponse{}, fmt.Errorf("delete_experience: experience %s is already staged for deletion", args.ID)
			}
		}
		d.draft.DeletedExperiences = append(d.draft.DeletedExperiences, contracts.DeletedExperience(args))
	}
	clearTargetLinks(&d.draft, args.ID)
	if err := d.check(); err != nil {
		return contracts.ExperienceResponse{}, err
	}
	return contracts.ExperienceResponse{Impacts: d.Impacts()}, nil
}

func (d *DraftEditor) Conclude() (contracts.ConclusionResponse, error) {
	if d.draft.Empty() {
		d.outcome = "Nothing was staged, so nothing was saved."
		return contracts.ConclusionResponse{Outcome: d.outcome}, nil
	}

	if impacts := d.Impacts(); len(impacts) > 0 {
		return contracts.ConclusionResponse{}, fmt.Errorf("unresolved impacts: %s", impactList(impacts))
	}

	saved := d.savedReport()
	if err := d.store.Apply(change(d.draft)); err != nil {
		return contracts.ConclusionResponse{}, err
	}

	d.outcome = saved
	d.draft = Draft{}
	return contracts.ConclusionResponse{Outcome: d.outcome}, nil
}

func (d *DraftEditor) check() error {
	return d.store.Check(change(d.draft))
}

func (d *DraftEditor) Impacts() []contracts.Impact {
	written := ds.NewSet[uuid.UUID]()
	changed := ds.NewSet[uuid.UUID]()
	for _, memory := range d.draft.AddedMemories {
		written.Add(memory.ID)
	}
	for _, memory := range d.draft.UpdatedMemories {
		written.Add(memory.ID)
		changed.Add(memory.ID)
	}
	for _, deleted := range d.draft.DeletedMemories {
		written.Add(deleted.ID)
		changed.Add(deleted.ID)
	}
	for _, deleted := range d.draft.DeletedExperiences {
		changed.Add(deleted.ID)
	}
	for _, brief := range d.draft.UpdatedProjectBriefs {
		written.Add(brief.ProjectID)
	}

	var impacts []contracts.Impact
	add := func(kind contracts.ImpactKind, id uuid.UUID, why string) {
		for i := range impacts {
			if impacts[i].Kind == kind && impacts[i].ID == id {
				impacts[i].Why += "; " + why
				return
			}
		}
		impacts = append(impacts, contracts.Impact{Kind: kind, ID: id, Why: why})
	}

	changedIDs := changed.ToSlice()
	slices.SortFunc(changedIDs, compareUUID)
	for _, id := range changedIDs {
		incoming := d.incomingLinks(id)
		for _, from := range slices.SortedFunc(maps.Keys(incoming), compareUUID) {
			if written.Exists(from) {
				continue
			}
			switch incoming[from] {
			case store.EdgeBriefSource:
				add(contracts.ImpactProjectBrief, from, "it cites memory "+id.String()+", which this job changes")
			case store.EdgeGeneralizes:
				add(contracts.ImpactMemory, from, "it links to memory "+id.String()+", which this job changes")
			case store.EdgeEvidencedBy:
				add(contracts.ImpactMemory, from, "its evidence "+id.String()+" is removed by this job")
			}
		}
	}
	slices.SortStableFunc(impacts, func(a, b contracts.Impact) int {
		if c := strings.Compare(string(a.Kind), string(b.Kind)); c != 0 {
			return c
		}
		return compareUUID(a.ID, b.ID)
	})
	return impacts
}

func (d *DraftEditor) outgoingLinks(id uuid.UUID) store.LinkSet {
	if links, ok := d.draft.Links[id]; ok {
		return links
	}
	links := store.LinkSet{}
	for _, edge := range d.store.OutgoingLinks(id) {
		links[edge.To] = edge.Type
	}
	return links
}

func (d *DraftEditor) incomingLinks(id uuid.UUID) map[uuid.UUID]store.EdgeType {
	incoming := map[uuid.UUID]store.EdgeType{}
	for _, edge := range d.store.IncomingLinks(id) {
		incoming[edge.From] = edge.Type
	}
	for from, links := range d.draft.Links {
		if edgeType, ok := links[id]; ok {
			incoming[from] = edgeType
		} else {
			delete(incoming, from)
		}
	}
	return incoming
}

func (d *DraftEditor) memoryByID(id uuid.UUID) (store.Memory, bool) {
	if memory, ok := draftMemory(d.draft, id); ok {
		return memory, true
	}
	meta, ok := d.store.GetMemory(id)
	if !ok {
		return store.Memory{}, false
	}
	return store.Memory{MemoryMeta: meta}, true
}

func (d *DraftEditor) replaceGeneralizesLinks(id uuid.UUID, generalizes []uuid.UUID) store.LinkSet {
	links := store.LinkSet{}
	for to, edgeType := range d.outgoingLinks(id) {
		if edgeType == store.EdgeEvidencedBy {
			links[to] = edgeType
		}
	}
	for _, generalizesID := range generalizes {
		links[generalizesID] = store.EdgeGeneralizes
	}
	return links
}

func (d *DraftEditor) currentBrief(project uuid.UUID) (contracts.ProjectBriefResponse, error) {
	response := contracts.ProjectBriefResponse{ProjectID: project}

	if staged, ok := stagedBrief(d.draft, project); ok {
		response.Revision = staged.Revision
		response.TLDR = staged.TLDR
		response.Direction = staged.Direction
		response.CurrentWork = staged.CurrentWork
		response.Decisions = staged.Decisions
		response.Architecture = staged.Architecture
		response.Sources = slices.Clone(staged.Sources)
		return response, nil
	}

	brief, err := d.store.ReadProjectBrief(project)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if project != d.project {
			return contracts.ProjectBriefResponse{}, fmt.Errorf("project %s has no brief; a new brief can only be written for this session's project %s, so omit project_id or check the id", project, d.project)
		}
	case err != nil:
		return contracts.ProjectBriefResponse{}, err
	}

	response.Revision = brief.Revision
	response.TLDR = brief.TLDR
	response.Direction = brief.Direction
	response.CurrentWork = brief.CurrentWork
	response.Decisions = brief.Decisions
	response.Architecture = brief.Architecture

	for _, edge := range d.store.OutgoingLinks(project) {
		if edge.Type == store.EdgeBriefSource {
			response.Sources = append(response.Sources, edge.To)
		}
	}
	return response, nil
}

func (d *DraftEditor) projectFor(scope contracts.Scope) (uuid.UUID, error) {
	switch scope {
	case contracts.ScopeShared:
		return uuid.Nil, nil
	case contracts.ScopeProject:
		return d.project, nil
	}
	return uuid.Nil, fmt.Errorf("add_memory: scope %q is not project or shared", scope)
}

func (d Draft) Empty() bool {
	return d.Experience == nil && len(d.AddedMemories) == 0 && len(d.UpdatedMemories) == 0 &&
		len(d.DeletedMemories) == 0 && len(d.DeletedExperiences) == 0 && len(d.UpdatedProjectBriefs) == 0
}

func change(draft Draft) store.Change {
	change := store.Change{
		Experience:   draft.Experience,
		Add:          draft.AddedMemories,
		Update:       draft.UpdatedMemories,
		ReplaceLinks: draft.Links,
	}

	change.DeleteExperiences = make([]uuid.UUID, 0, len(draft.DeletedExperiences))
	for _, deleted := range draft.DeletedExperiences {
		change.DeleteExperiences = append(change.DeleteExperiences, deleted.ID)
	}

	for _, brief := range draft.UpdatedProjectBriefs {
		change.ProjectBriefs = append(change.ProjectBriefs, store.ProjectBrief{
			ProjectBriefMeta: store.ProjectBriefMeta{ProjectID: brief.ProjectID},
			TLDR:             brief.TLDR,
			Direction:        brief.Direction,
			CurrentWork:      brief.CurrentWork,
			Decisions:        brief.Decisions,
			Architecture:     brief.Architecture,
		})
	}

	for _, deleted := range draft.DeletedMemories {
		change.DeleteMemories = append(change.DeleteMemories, deleted.ID)
	}
	return change
}

func experienceCited(draft Draft) bool {
	if draft.Experience == nil {
		return true
	}
	for _, links := range draft.Links {
		if links[draft.Experience.ID] == store.EdgeEvidencedBy {
			return true
		}
	}
	return false
}

func stagedMemory(draft Draft, id uuid.UUID) (memory store.Memory, inAdded bool, ok bool) {
	for _, memory := range draft.AddedMemories {
		if memory.ID == id {
			return memory, true, true
		}
	}
	for _, memory := range draft.UpdatedMemories {
		if memory.ID == id {
			return memory, false, true
		}
	}
	return store.Memory{}, false, false
}

func draftMemory(draft Draft, id uuid.UUID) (store.Memory, bool) {
	memory, _, ok := stagedMemory(draft, id)
	return memory, ok
}

func DoesDraftDeletesSpecificMemory(draft Draft, id uuid.UUID) bool {
	for _, deleted := range draft.DeletedMemories {
		if deleted.ID == id {
			return true
		}
	}
	return false
}

func stagedBrief(draft Draft, project uuid.UUID) (contracts.ProjectBriefEdit, bool) {
	for _, brief := range draft.UpdatedProjectBriefs {
		if brief.ProjectID == project {
			return brief, true
		}
	}
	return contracts.ProjectBriefEdit{}, false
}

func (d *DraftEditor) checkMemoryIDs(field string, ids []uuid.UUID) error {
	for _, id := range ids {
		if d.draft.Experience != nil && d.draft.Experience.ID == id {
			return fmt.Errorf("%s takes memory ids; %s is the staged experience", field, id)
		}
		if _, ok := d.store.Experience(id); ok {
			return fmt.Errorf("%s takes memory ids; %s is an experience", field, id)
		}
		if DoesDraftDeletesSpecificMemory(d.draft, id) {
			return fmt.Errorf("%s: memory %s is staged for deletion in this job", field, id)
		}
		if _, ok := d.memoryByID(id); !ok {
			return fmt.Errorf("%s: %s is not a memory; find memory ids with %s", field, id, contracts.SearchSimilarMemoriesTool)
		}
	}
	return nil
}

func (d *DraftEditor) updateEvidence(memoryID uuid.UUID, add, remove []uuid.UUID) error {
	added := ds.NewSet[uuid.UUID]()
	for _, id := range add {
		if err := d.checkExperienceID(id); err != nil {
			return fmt.Errorf("add_experience_ids: %w", err)
		}
		added.Add(id)
	}

	current := d.outgoingLinks(memoryID)
	for _, id := range remove {
		if added.Exists(id) {
			return fmt.Errorf("experience %s is both added and removed", id)
		}
		if current[id] != store.EdgeEvidencedBy {
			return fmt.Errorf("remove_experience_ids: %s is not evidence of memory %s; get_memory lists its evidence", id, memoryID)
		}
	}

	links := maps.Clone(current)
	for _, id := range remove {
		delete(links, id)
	}
	for _, id := range added.ToSlice() {
		links[id] = store.EdgeEvidencedBy
	}
	d.draft.Links[memoryID] = links
	return nil
}

func (d *DraftEditor) checkExperienceID(id uuid.UUID) error {
	if d.draft.Experience != nil && d.draft.Experience.ID == id {
		return nil
	}
	if _, ok := d.memoryByID(id); ok {
		return fmt.Errorf("experience_id takes an experience id; %s is a memory", id)
	}

	if slices.ContainsFunc(d.draft.DeletedExperiences, func(deleted contracts.DeletedExperience) bool { return deleted.ID == id }) {
		return fmt.Errorf("experience_id: experience %s is staged for deletion in this job", id)
	}

	if _, ok := d.store.Experience(id); !ok {
		return fmt.Errorf("experience_id: %s is not an experience; stage one with %s or find one with %s", id, contracts.AddExperienceTool, contracts.SearchSimilarExperiencesTool)
	}
	return nil
}

func sameBrief(edit contracts.ProjectBriefEdit, current contracts.ProjectBriefResponse) bool {
	return edit.TLDR == current.TLDR &&
		edit.Direction == current.Direction &&
		edit.CurrentWork == current.CurrentWork &&
		edit.Decisions == current.Decisions &&
		edit.Architecture == current.Architecture &&
		sameIDs(edit.Sources, current.Sources)
}

func sameIDs(left, right []uuid.UUID) bool {
	if len(left) != len(right) {
		return false
	}
	a := slices.Clone(left)
	b := slices.Clone(right)
	slices.SortFunc(a, compareUUID)
	slices.SortFunc(b, compareUUID)
	return slices.Equal(a, b)
}

func memoryView(memory store.Memory) contracts.MemoryView {
	return contracts.MemoryView{
		ID: memory.ID, Scope: store.ScopeName(memory.ProjectID), Title: memory.Title,
		Description: memory.Description, Condition: memory.Condition, Exception: memory.Exception,
		Triggers: memory.Triggers, Tags: memory.Tags, Body: memory.Body,
	}
}

func experienceView(experience *store.Experience) *contracts.ExperienceView {
	if experience == nil {
		return nil
	}
	return &contracts.ExperienceView{
		ID: experience.ID, Summary: experience.Summary, Keywords: experience.Keywords,
		Body: strings.TrimSpace(experience.WhatHappened + "\n\n" + experience.WhyItMatters),
	}
}

func (d *DraftEditor) savedReport() string {
	var experiences, memories []string
	if d.draft.Experience != nil {
		experiences = append(experiences, savedLine("added", d.draft.Experience.Summary))
	}
	for _, deleted := range d.draft.DeletedExperiences {
		if experience, ok := d.store.Experience(deleted.ID); ok {
			experiences = append(experiences, savedLine("deleted", experience.Summary))
		}
	}

	for _, memory := range d.draft.AddedMemories {
		memories = d.appendSavedMemory(memories, "added", memory.MemoryMeta)
	}
	for _, memory := range d.draft.UpdatedMemories {
		memories = d.appendSavedMemory(memories, "updated", memory.MemoryMeta)
	}
	for _, deleted := range d.draft.DeletedMemories {
		if memory, ok := d.store.GetMemory(deleted.ID); ok {
			memories = d.appendSavedMemory(memories, "deleted", memory)
		}
	}

	if len(experiences) == 0 && len(memories) == 0 {
		return "Saved; no memory or experience of this project changed."
	}
	lines := []string{"Saved:"}
	for _, section := range []struct {
		name  string
		lines []string
	}{{"experiences", experiences}, {"memories", memories}} {
		if len(section.lines) > 0 {
			lines = append(lines, section.name+":")
			lines = append(lines, section.lines...)
		}
	}
	return strings.Join(lines, "\n")
}

func (d *DraftEditor) appendSavedMemory(lines []string, action string, memory store.MemoryMeta) []string {
	scope := "project"
	switch memory.ProjectID {
	case uuid.Nil:
		scope = "shared"
	case d.project:
	default:
		return lines
	}
	return append(lines, savedLine(action, fmt.Sprintf("[%s] %s — %s", scope, memory.Title, memory.Description)))
}

func savedLine(action, text string) string {
	return fmt.Sprintf("  %-7s %s", action, text)
}

func impactList(impacts []contracts.Impact) string {
	parts := make([]string, 0, len(impacts))
	for _, impact := range impacts {
		parts = append(parts, fmt.Sprintf("%s %s", impact.Kind, impact.ID))
	}
	return strings.Join(parts, ", ")
}

func compareUUID(left, right uuid.UUID) int {
	return bytes.Compare(left[:], right[:])
}

func searchLimit(limit int) int {
	if limit <= 0 {
		return 5
	}
	return min(limit, 5)
}

func upsertProjectBrief(briefs []contracts.ProjectBriefEdit, brief contracts.ProjectBriefEdit) []contracts.ProjectBriefEdit {
	for i := range briefs {
		if briefs[i].ProjectID == brief.ProjectID {
			briefs[i] = brief
			return briefs
		}
	}
	return append(briefs, brief)
}

func upsertMemory(memories []store.Memory, memory store.Memory) []store.Memory {
	for i := range memories {
		if memories[i].ID == memory.ID {
			memories[i] = memory
			return memories
		}
	}
	return append(memories, memory)
}

func findMemory(memories []store.Memory, id uuid.UUID) int {
	for i := range memories {
		if memories[i].ID == id {
			return i
		}
	}
	return -1
}

func removeMemoryAt(memories []store.Memory, id uuid.UUID) []store.Memory {
	if index := findMemory(memories, id); index != -1 {
		return slices.Delete(memories, index, index+1)
	}
	return memories
}

func clearTargetLinks(draft *Draft, target uuid.UUID) {
	for _, links := range draft.Links {
		delete(links, target)
	}
}

func removeBriefSources(draft *Draft, memoryID uuid.UUID) {
	for i := range draft.UpdatedProjectBriefs {
		draft.UpdatedProjectBriefs[i].Sources = slices.DeleteFunc(
			slices.Clone(draft.UpdatedProjectBriefs[i].Sources),
			func(id uuid.UUID) bool {
				return id == memoryID
			},
		)
	}
}

func NewLearningJob(memoryStore *store.MemoryStore, indexes *Indexes, project uuid.UUID, report contracts.LearnFromExperienceArgs) (contracts.LearningJob, error) {
	job := contracts.LearningJob{Report: report}
	query := strings.Join([]string{report.Observed, report.Context, report.WhyItMatters, report.PrincipleHint}, " ")
	if indexes != nil {
		for _, hit := range indexes.SearchMemories(Query{Text: query, Reach: EveryProjectSame, Limit: RecallLimit}).Hits {
			job.Similar = append(job.Similar, contracts.MemoryHit{
				ID: hit.Memory.ID, Title: hit.Memory.Title, Scope: store.ScopeName(hit.Memory.ProjectID),
				Description: hit.Memory.Description, Condition: hit.Memory.Condition, Exception: hit.Memory.Exception,
			})
		}
		for _, hit := range indexes.SearchExperiences(query, RecallLimit).Hits {
			if meta, ok := memoryStore.Experience(hit.ID); ok {
				job.SimilarExperiences = append(job.SimilarExperiences, contracts.ExperienceHit{ID: hit.ID, Summary: meta.Summary})
			}
		}
	}
	brief, err := memoryStore.ReadProjectBrief(project)
	switch {
	case err == nil:
		if text := brief.Render(); text != "" {
			job.Brief = &contracts.ProjectBriefUpdate{Revision: brief.Revision, Brief: text}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return contracts.LearningJob{}, fmt.Errorf("learning job: read project brief: %w", err)
	}
	return job, nil
}
