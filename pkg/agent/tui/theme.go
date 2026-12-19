package tui

import (
	"image/color"

	"charm.land/bubbles/v2/textarea"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
)

// Everforest Dark is the harness's only visual theme. Keeping it in code makes
// every component share the same semantic colors without a theme subsystem.
var everforest = struct {
	Background color.Color
	Surface    color.Color
	SurfaceAlt color.Color
	Text       color.Color
	Muted      color.Color
	Faint      color.Color
	Red        color.Color
	Orange     color.Color
	Yellow     color.Color
	Green      color.Color
	Aqua       color.Color
	Blue       color.Color
	Purple     color.Color

	// Diff row backgrounds (Everforest bg_red / bg_green).
	DiffInsertBg color.Color
	DiffDeleteBg color.Color

	// AttentionBg is the band a pending human decision sits on: Everforest's
	// bg_yellow, the palette's own surface for a highlighted region.
	AttentionBg color.Color

	// UserBg is the band under the human's own messages: between Surface and
	// SurfaceAlt, lighter than the chat yet apart from inline code's Surface.
	UserBg color.Color

	// SelectionBg is the band a list cursor sits on. It is the green-tinted
	// tone of the diff-insert surface, one step above SurfaceAlt, so a chosen
	// row reads as chosen without a border to carry it.
	SelectionBg color.Color
}{
	Background: lipgloss.Color("#272e33"),
	Surface:    lipgloss.Color("#2e383c"),
	SurfaceAlt: lipgloss.Color("#374145"),
	UserBg:     lipgloss.Color("#323c41"),
	Text:       lipgloss.Color("#d3c6aa"),
	Muted:      lipgloss.Color("#859289"),
	Faint:      lipgloss.Color("#7a8478"), // Everforest grey0, the terminal's bright black
	Red:        lipgloss.Color("#e67e80"),
	Orange:     lipgloss.Color("#e69875"),
	Yellow:     lipgloss.Color("#dbbc7f"),
	Green:      lipgloss.Color("#a7c080"),
	Aqua:       lipgloss.Color("#83c092"),
	Blue:       lipgloss.Color("#7fbbb3"),
	Purple:     lipgloss.Color("#d699b6"),

	DiffInsertBg: lipgloss.Color("#425047"),
	DiffDeleteBg: lipgloss.Color("#514045"),

	AttentionBg: lipgloss.Color("#4d4c43"), // Everforest bg_yellow

	SelectionBg: lipgloss.Color("#425047"), // Everforest bg_green
}

const appName = "InfaiW"

type harnessStyles struct {
	app        lipgloss.Style
	header     lipgloss.Style
	brand      lipgloss.Style
	headerMeta lipgloss.Style
	composer   lipgloss.Style
	// composerWaiting frames the composer while it cannot take input: it keeps
	// the palette's plain grey, so a green frame means typing goes in. The
	// policy chip keeps its own colour either way.
	composerWaiting  lipgloss.Style
	composerEdge     lipgloss.Style
	composerEdgeWait lipgloss.Style
	policyPill       lipgloss.Style
	policyPillCustom lipgloss.Style
	policyPillFlash  lipgloss.Style
	queuePill        lipgloss.Style
	status           lipgloss.Style
	statusBusy       lipgloss.Style
	statusWaiting    lipgloss.Style
	// statusOpen is a session the engine holds and is not working on: it is
	// ready for a prompt, which reads as "go", not as "wait".
	statusOpen      lipgloss.Style
	statusConcluded lipgloss.Style
	statusRow       lipgloss.Style
	// One hue per agent kind, kept apart from the status colours: the kind says
	// who runs the session, the status says what it is doing.
	agentInteractive    lipgloss.Style
	agentSidecar        lipgloss.Style
	agentExperienceLoop lipgloss.Style
	agentLoop           lipgloss.Style
	agentSwarm          lipgloss.Style
	hitl                lipgloss.Style
	hitlFlag            lipgloss.Style
	hitlTitle           lipgloss.Style
	hitlName            lipgloss.Style
	hitlBody            lipgloss.Style
	hitlMuted           lipgloss.Style
	sessionName         lipgloss.Style
	muted               lipgloss.Style
	recallTitle         lipgloss.Style
	recallMeta          lipgloss.Style
	recallWarn          lipgloss.Style
	recallWhy           lipgloss.Style
	recallIcon          lipgloss.Style
	userMarker          lipgloss.Style
	assistant           lipgloss.Style
	imageBadge          lipgloss.Style
	artifactBadge       lipgloss.Style
	// sidecarBadge carries the attribution line a sidecar writes ahead of its
	// answer: a chip reads as a header, where the raw brackets read as text.
	sidecarBadge lipgloss.Style
	// evalPassBadge/evalFailBadge are the acceptance-script gate: the same chip
	// shape as a sidecar's attribution, coloured by outcome.
	evalPassBadge lipgloss.Style
	evalFailBadge lipgloss.Style
	thinking      lipgloss.Style
	system        lipgloss.Style
	event         lipgloss.Style
	error         lipgloss.Style
	tool          lipgloss.Style
	skill         lipgloss.Style
	modalBody     lipgloss.Style
	screenTitle   lipgloss.Style
	screenBody    lipgloss.Style
	screenRow     lipgloss.Style
	screenSel     lipgloss.Style
	// selection is the band a mouse selection sits on. It is a background-only
	// style, so the text under it keeps whatever foreground the terminal would
	// have given it, and it reuses the list cursor's colour: the harness has one
	// way of saying "this is the part you chose".
	selection  lipgloss.Style
	active     lipgloss.Style
	inactive   lipgloss.Style
	menu       lipgloss.Style
	menuRow    lipgloss.Style
	menuActive lipgloss.Style
	// hint names a key the user can press. It takes Everforest's grey0 — the
	// terminal's bright black — so a shortcut reads as an aside beside the
	// marks that describe the session rather than as one of them.
	hint lipgloss.Style
	// The session-stats page's token bars, one hue per way a token was spent:
	// cachedTokens is the prompt the provider re-read from its cache,
	// freshTokens is everything processed for the first time, reasoningTokens is
	// the model's own thinking, and tokenRest is what a bar leaves empty. The
	// same hue means the same thing wherever the bars use it.
	cachedTokens    lipgloss.Style
	freshTokens     lipgloss.Style
	reasoningTokens lipgloss.Style
	tokenRest       lipgloss.Style
	scrollTrack     lipgloss.Style
	scrollThumb     lipgloss.Style
}

func (s harnessStyles) heading(section string, background color.Color) string {
	return s.brand.Background(background).Render(appName) +
		s.headerMeta.Background(background).Render(" · ") +
		s.sessionName.Background(background).Render(section)
}

func newHarnessStyles() harnessStyles {
	return harnessStyles{
		app:              lipgloss.NewStyle().Background(everforest.Background).Foreground(everforest.Text),
		header:           lipgloss.NewStyle().Background(everforest.Surface).Foreground(everforest.Text).Padding(0, 1),
		brand:            lipgloss.NewStyle().Foreground(everforest.Green).Bold(true),
		headerMeta:       lipgloss.NewStyle().Foreground(everforest.Muted),
		composer:         lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(everforest.Green).Padding(0, 1),
		composerWaiting:  lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(everforest.SurfaceAlt).Padding(0, 1),
		composerEdge:     lipgloss.NewStyle().Foreground(everforest.Green),
		composerEdgeWait: lipgloss.NewStyle().Foreground(everforest.SurfaceAlt),
		policyPill:       lipgloss.NewStyle().Background(everforest.Blue).Foreground(everforest.Background).Bold(true).Padding(0, 1),
		policyPillCustom: lipgloss.NewStyle().Background(everforest.Orange).Foreground(everforest.Background).Bold(true).Padding(0, 1),
		policyPillFlash:  lipgloss.NewStyle().Background(everforest.Yellow).Foreground(everforest.Background).Bold(true).Padding(0, 1),
		queuePill:        lipgloss.NewStyle().Background(everforest.Purple).Foreground(everforest.Background).Bold(true).Padding(0, 1),
		status:           lipgloss.NewStyle().Foreground(everforest.Muted),
		statusBusy:       lipgloss.NewStyle().Foreground(everforest.Yellow).Bold(true),
		statusWaiting:    lipgloss.NewStyle().Foreground(everforest.Orange).Bold(true),
		// A session the engine holds and is not working on reads as "go", so it
		// takes the palette's go colour; one that has ended takes the quieter
		// aqua, which keeps "open and waiting" from reading as "finished".
		statusOpen:          lipgloss.NewStyle().Foreground(everforest.Green),
		statusConcluded:     lipgloss.NewStyle().Foreground(everforest.Aqua),
		statusRow:           lipgloss.NewStyle().Foreground(everforest.Muted).PaddingRight(1),
		agentInteractive:    lipgloss.NewStyle().Foreground(everforest.Green),
		agentSidecar:        lipgloss.NewStyle().Foreground(everforest.Blue),
		agentExperienceLoop: lipgloss.NewStyle().Foreground(everforest.Purple),
		agentLoop:           lipgloss.NewStyle().Foreground(everforest.Purple),
		agentSwarm:          lipgloss.NewStyle().Foreground(everforest.Orange),

		// A pending decision gets a tinted band instead of a border, so it reads
		// as reserved space without any frame to get wrong. Every style on the
		// band carries the band's own background: a foreground-only style would
		// punch the terminal's background through the row.
		hitl:      lipgloss.NewStyle().Background(everforest.AttentionBg),
		hitlFlag:  lipgloss.NewStyle().Background(everforest.AttentionBg).Foreground(everforest.Yellow).Bold(true),
		hitlTitle: lipgloss.NewStyle().Background(everforest.AttentionBg).Foreground(everforest.Orange).Bold(true),
		hitlName:  lipgloss.NewStyle().Background(everforest.AttentionBg).Foreground(everforest.Purple).Bold(true),
		hitlBody:  lipgloss.NewStyle().Background(everforest.AttentionBg).Foreground(everforest.Text),
		hitlMuted: lipgloss.NewStyle().Background(everforest.AttentionBg).Foreground(everforest.Muted),
		// The session name is a title, not a state: it takes weight instead of a
		// hue, so every colour on the session row is left to mean kind or status.
		sessionName: lipgloss.NewStyle().Foreground(everforest.Text).Bold(true),
		muted:       lipgloss.NewStyle().Foreground(everforest.Muted),
		recallTitle: lipgloss.NewStyle().Foreground(everforest.Text).Bold(true),
		recallMeta:  lipgloss.NewStyle().Foreground(everforest.Aqua),
		recallWarn:  lipgloss.NewStyle().Foreground(everforest.Orange).Bold(true),
		recallWhy:   lipgloss.NewStyle().Foreground(everforest.Yellow).Bold(true),
		recallIcon:  lipgloss.NewStyle().Foreground(everforest.Purple),
		userMarker:  lipgloss.NewStyle().Foreground(everforest.Blue).Bold(true),
		assistant:   lipgloss.NewStyle().Foreground(everforest.Text),
		imageBadge:  lipgloss.NewStyle().Background(everforest.Green).Foreground(everforest.Background).Bold(true),
		// A model-produced image gets the warmer chip, so it reads as produced
		// rather than attached.
		artifactBadge: lipgloss.NewStyle().Background(everforest.Orange).Foreground(everforest.Background).Bold(true),
		sidecarBadge:  lipgloss.NewStyle().Background(everforest.Blue).Foreground(everforest.Background).Bold(true).Padding(0, 1),
		evalPassBadge: lipgloss.NewStyle().Background(everforest.Green).Foreground(everforest.Background).Bold(true).Padding(0, 1),
		evalFailBadge: lipgloss.NewStyle().Background(everforest.Red).Foreground(everforest.Background).Bold(true).Padding(0, 1),
		thinking:      lipgloss.NewStyle().Foreground(everforest.Muted).Italic(true),
		system:        lipgloss.NewStyle().Foreground(everforest.Purple),
		event:         lipgloss.NewStyle().Foreground(everforest.Orange),
		error:         lipgloss.NewStyle().Foreground(everforest.Red),
		tool:          lipgloss.NewStyle().Foreground(everforest.Muted),
		skill:         lipgloss.NewStyle().Foreground(everforest.Aqua),
		modalBody:     lipgloss.NewStyle().Background(everforest.Surface).Foreground(everforest.Muted),
		screenTitle:   lipgloss.NewStyle().Foreground(everforest.Green).Bold(true),
		screenBody:    lipgloss.NewStyle().Foreground(everforest.Muted),
		screenRow:     lipgloss.NewStyle().Foreground(everforest.Text),
		screenSel:     lipgloss.NewStyle().Background(everforest.SelectionBg).Foreground(everforest.Yellow).Bold(true),
		selection:     lipgloss.NewStyle().Background(everforest.SelectionBg),
		active:        lipgloss.NewStyle().Foreground(everforest.Green).Bold(true),
		inactive:      lipgloss.NewStyle().Foreground(everforest.Muted),
		menu:          lipgloss.NewStyle().Background(everforest.Surface).BorderLeft(true).BorderStyle(lipgloss.ThickBorder()).BorderForeground(everforest.Green),
		menuRow:       lipgloss.NewStyle().Background(everforest.Surface).Foreground(everforest.Text),
		menuActive:    lipgloss.NewStyle().Background(everforest.SurfaceAlt).Foreground(everforest.Yellow).Bold(true),
		hint:          lipgloss.NewStyle().Foreground(everforest.Faint),
		// Green is the palette's "kept" colour and aqua its telemetry colour, so
		// the prompt a provider re-read is green and the rest is aqua; reasoning
		// takes the secondary accent, because it is work the reader never sees.
		cachedTokens:    lipgloss.NewStyle().Foreground(everforest.Green),
		freshTokens:     lipgloss.NewStyle().Foreground(everforest.Aqua),
		reasoningTokens: lipgloss.NewStyle().Foreground(everforest.Purple),
		tokenRest:       lipgloss.NewStyle().Foreground(everforest.SurfaceAlt),
		scrollTrack:     lipgloss.NewStyle().Background(everforest.SurfaceAlt),
		scrollThumb:     lipgloss.NewStyle().Background(everforest.Muted),
	}
}

// styleTextarea paints a textarea for the two states it has: accepting input,
// and waiting on a decision that owns the keyboard. A waiting one keeps its
// draft but greys out and stops drawing a cursor. Textareas carry no prompt, so
// the cursor is the only thing left to colour by state.
func styleTextarea(input *textarea.Model, waiting bool) {
	text, cursor := everforest.Text, everforest.Green
	if waiting {
		text, cursor = everforest.Muted, everforest.Muted
	}
	s := input.Styles()
	s.Focused.Base = lipgloss.NewStyle().Foreground(text)
	s.Focused.Text = lipgloss.NewStyle().Foreground(text)
	s.Focused.Placeholder = lipgloss.NewStyle().Foreground(everforest.Muted)
	s.Focused.CursorLine = lipgloss.NewStyle()
	s.Focused.Selection = lipgloss.NewStyle().Background(everforest.SurfaceAlt)
	s.Blurred = s.Focused
	s.Cursor.Color = cursor
	input.SetStyles(s)
	input.SetVirtualCursor(!waiting)
}

func everforestMarkdownStyle() ansi.StyleConfig {
	cfg := styles.DarkStyleConfig
	margin := uint(0)
	text := "#d3c6aa"
	muted := "#859289"
	green := "#a7c080"
	aqua := "#83c092"
	blue := "#7fbbb3"
	purple := "#d699b6"
	red := "#e67e80"
	orange := "#e69875"
	yellow := "#dbbc7f"
	surface := "#2e383c"
	diffDelete := "#514045"

	cfg.Document.Margin = &margin
	cfg.Document.Color = &text
	cfg.BlockQuote.Color = &muted
	cfg.Paragraph.Color = &text
	cfg.List.Color = &text
	cfg.Heading.Color = &green
	cfg.H1.Color = &yellow
	cfg.H1.BackgroundColor = &surface
	cfg.H2.Color = &green
	cfg.H3.Color = &aqua
	cfg.H4.Color = &blue
	cfg.H5.Color = &purple
	cfg.H6.Color = &aqua
	cfg.Text.Color = &text
	cfg.Strikethrough.Color = &muted
	cfg.Emph.Color = &text
	cfg.Strong.Color = &yellow
	cfg.HorizontalRule.Color = &muted
	cfg.Item.Color = &green
	cfg.Enumeration.Color = &green
	cfg.Task.Color = &green
	cfg.Link.Color = &blue
	cfg.LinkText.Color = &aqua
	cfg.Image.Color = &purple
	cfg.ImageText.Color = &muted
	cfg.Code.Color = &red
	cfg.Code.BackgroundColor = &surface
	cfg.CodeBlock.Color = &text
	cfg.CodeBlock.Margin = &margin
	cfg.Table.Color = &text
	cfg.DefinitionList.Color = &text
	cfg.DefinitionTerm.Color = &yellow
	cfg.DefinitionDescription.Color = &text
	cfg.HTMLBlock.Color = &muted
	cfg.HTMLSpan.Color = &muted
	if cfg.CodeBlock.Chroma != nil {
		chroma := cfg.CodeBlock.Chroma
		chroma.Text.Color = &text
		chroma.Error.Color = &red
		chroma.Error.BackgroundColor = &diffDelete
		chroma.Comment.Color = &muted
		chroma.CommentPreproc.Color = &orange
		chroma.Keyword.Color = &purple
		chroma.KeywordReserved.Color = &red
		chroma.KeywordNamespace.Color = &aqua
		chroma.KeywordType.Color = &yellow
		chroma.Operator.Color = &orange
		chroma.Punctuation.Color = &muted
		chroma.Name.Color = &text
		chroma.NameBuiltin.Color = &aqua
		chroma.NameTag.Color = &red
		chroma.NameAttribute.Color = &yellow
		chroma.NameClass.Color = &yellow
		chroma.NameConstant.Color = &purple
		chroma.NameDecorator.Color = &orange
		chroma.NameException.Color = &red
		chroma.NameFunction.Color = &green
		chroma.NameOther.Color = &text
		chroma.Literal.Color = &orange
		chroma.LiteralNumber.Color = &purple
		chroma.LiteralDate.Color = &aqua
		chroma.LiteralString.Color = &green
		chroma.LiteralStringEscape.Color = &yellow
		chroma.GenericDeleted.Color = &red
		chroma.GenericEmph.Color = &text
		chroma.GenericInserted.Color = &green
		chroma.GenericStrong.Color = &yellow
		chroma.GenericSubheading.Color = &aqua
		chroma.Background.BackgroundColor = &surface
	}
	return cfg
}

func everforestThinkingMarkdownStyle() ansi.StyleConfig {
	cfg := everforestMarkdownStyle()
	muted := "#859289"
	setMarkdownForeground(&cfg, &muted)
	cfg.H1.BackgroundColor = nil
	cfg.CodeBlock.Chroma = nil
	return cfg
}

func setMarkdownForeground(cfg *ansi.StyleConfig, foreground *string) {
	for _, target := range []**string{
		&cfg.Document.Color,
		&cfg.BlockQuote.Color,
		&cfg.Paragraph.Color,
		&cfg.List.Color,
		&cfg.Heading.Color,
		&cfg.H1.Color,
		&cfg.H2.Color,
		&cfg.H3.Color,
		&cfg.H4.Color,
		&cfg.H5.Color,
		&cfg.H6.Color,
		&cfg.Text.Color,
		&cfg.Strikethrough.Color,
		&cfg.Emph.Color,
		&cfg.Strong.Color,
		&cfg.HorizontalRule.Color,
		&cfg.Item.Color,
		&cfg.Enumeration.Color,
		&cfg.Task.Color,
		&cfg.Link.Color,
		&cfg.LinkText.Color,
		&cfg.Image.Color,
		&cfg.ImageText.Color,
		&cfg.Code.Color,
		&cfg.CodeBlock.Color,
		&cfg.Table.Color,
		&cfg.DefinitionList.Color,
		&cfg.DefinitionTerm.Color,
		&cfg.DefinitionDescription.Color,
		&cfg.HTMLBlock.Color,
		&cfg.HTMLSpan.Color,
	} {
		*target = foreground
	}
}

func themeBackground() color.Color { return everforest.Background }
func themeForeground() color.Color { return everforest.Text }
