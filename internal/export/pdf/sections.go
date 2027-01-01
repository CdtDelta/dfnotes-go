package pdf

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"dfnotes-go/internal/ioc"
	"dfnotes-go/internal/models"
	"dfnotes-go/internal/services"
	"dfnotes-go/internal/timeline"
	"dfnotes-go/internal/verify"
)

// sectionHeading writes a bold section heading and adds a PDF bookmark.
// Returns the link ID (set at current position) for TOC use.
func sectionHeading(p *fpdf.Fpdf, title string, level int) int {
	link := p.AddLink()
	p.SetLink(link, -1, -1)
	p.SetFont("DejaVu", "", fontSizeH1)
	p.SetTextColor(30, 30, 30)
	p.Bookmark(title, level, -1)
	p.MultiCell(bodyWidth, lineHeight+2, title, "", "L", false)
	p.Ln(4)
	p.SetFont("DejaVu", "", fontSizeBody)
	p.SetTextColor(30, 30, 30)
	return link
}

func subHeading(p *fpdf.Fpdf, title string) {
	p.SetFont("DejaVu", "", fontSizeH2)
	p.SetTextColor(30, 30, 30)
	p.MultiCell(bodyWidth, lineHeight, title, "", "L", false)
	p.Ln(3)
	p.SetFont("DejaVu", "", fontSizeBody)
	p.SetTextColor(30, 30, 30)
}

func separator(p *fpdf.Fpdf) {
	y := p.GetY() + 2
	p.SetDrawColor(180, 180, 180)
	p.SetLineWidth(0.3)
	p.Line(marginLeft, y, marginLeft+bodyWidth, y)
	p.Ln(5)
}

// renderLabelValue renders a single label/value row with bold label and plain value.
func renderLabelValue(p *fpdf.Fpdf, label, value string, labelW float64) {
	p.SetFont("DejaVu", "", fontSizeSm)
	p.SetTextColor(30, 30, 30)
	p.SetX(marginLeft)
	p.Cell(labelW, lineHeight, label)
	p.SetFont("DejaVu", "", fontSizeSm)
	p.SetTextColor(30, 30, 30)
	p.Cell(bodyWidth-labelW, lineHeight, value)
	p.Ln(-1)
}

// BuildCoverPage renders page 1 of the PDF.
func BuildCoverPage(p *fpdf.Fpdf, req PDFRequest) {
	p.AddPage()
	cc := classColorFor(req.CaseData.Classification)

	// Large classification banner
	p.SetFillColor(cc.BgR, cc.BgG, cc.BgB)
	p.SetTextColor(cc.TextR, cc.TextG, cc.TextB)
	p.SetFont("DejaVu", "", 20)
	p.SetXY(0, 50)
	p.CellFormat(pageWidth, 18, req.CaseData.Classification, "", 1, "C", true, 0, "")
	p.Ln(12)

	// Case number and title
	p.SetFont("DejaVu", "", 18)
	p.SetTextColor(30, 30, 30)
	p.SetX(marginLeft)
	p.MultiCell(bodyWidth, 12, req.CaseData.CaseNumber+": "+req.CaseData.Title, "", "C", false)
	p.Ln(10)

	// Metadata rows
	metaRows := [][]string{
		{"Examiner:", req.ExaminerName},
		{"Organization:", req.CaseData.Organization},
		{"Case Password:", casePasswordLabel(req.CaseData.NoCasePassword)},
	}
	if req.CaseData.TicketNumber != "" {
		metaRows = append(metaRows, []string{"Ticket Number:", req.CaseData.TicketNumber})
	}
	metaRows = append(metaRows,
		[]string{"Case Created:", req.CaseData.CreatedAt},
		[]string{"PDF Exported:", req.ExportedAt.UTC().Format(time.RFC3339)},
		[]string{"dfnotes-go Version:", req.AppVersion},
	)

	p.SetTextColor(30, 30, 30)
	for _, row := range metaRows {
		p.SetX(marginLeft + 20)
		p.SetFont("DejaVu", "", fontSizeBody+1)
		p.Cell(50, lineHeight+1, row[0])
		p.SetFont("DejaVu", "", fontSizeBody+1)
		p.Cell(0, lineHeight+1, row[1])
		p.Ln(-1)
	}

	p.Ln(20)

	// SHA-256 note
	p.SetFont("DejaVu", "", fontSizeSm)
	p.SetTextColor(80, 80, 80)
	p.SetX(marginLeft)
	p.MultiCell(bodyWidth, lineHeight, "SHA-256 of this file is recorded in the accompanying .sha256 sidecar file.", "", "C", false)
}

func casePasswordLabel(noCasePassword bool) string {
	if noCasePassword {
		return "Not required (case protected by examiner login only)"
	}
	return "Required"
}

// BuildTOCPlaceholder adds the TOC page and returns the page number and Y where TOC content should start.
func BuildTOCPlaceholder(p *fpdf.Fpdf) (int, float64) {
	p.AddPage()
	page := p.PageNo()
	p.SetFont("DejaVu", "", fontSizeH1)
	p.SetTextColor(30, 30, 30)
	p.Bookmark("Table of Contents", 0, -1)
	p.MultiCell(bodyWidth, lineHeight+2, "Table of Contents", "", "L", false)
	p.Ln(4)
	y := p.GetY()
	return page, y
}

// FillTOC goes back to tocPage and writes section entries with page numbers.
func FillTOC(p *fpdf.Fpdf, tocPage int, tocY float64, entries []TOCEntry, lastPage int) {
	p.SetPage(tocPage)
	p.SetXY(marginLeft, tocY)
	p.SetFont("DejaVu", "", fontSizeBody+1)
	for _, e := range entries {
		p.SetTextColor(30, 30, 30)
		title := e.Name
		pageStr := fmt.Sprintf("%d", e.Page)
		// Dots fill
		dotW := bodyWidth - p.GetStringWidth(title) - p.GetStringWidth(pageStr) - 4
		dots := ""
		dotCharW := p.GetStringWidth(".")
		if dotCharW > 0 {
			n := int(dotW / dotCharW)
			if n > 0 {
				dots = " " + strings.Repeat(".", n) + " "
			}
		}
		p.SetX(marginLeft)
		p.SetFont("DejaVu", "", fontSizeBody+1)
		p.Cell(p.GetStringWidth(title)+2, lineHeight, title)
		p.SetTextColor(120, 120, 120)
		p.Cell(p.GetStringWidth(dots)+2, lineHeight, dots)
		p.SetTextColor(30, 30, 30)
		p.Cell(0, lineHeight, pageStr)
		p.Ln(-1)
	}
	p.SetPage(lastPage)
}

// TOCEntry records a section for the table of contents.
type TOCEntry struct {
	Name string
	Link int
	Page int
}

// BuildCaseFactsSection renders the Case Facts section.
func BuildCaseFactsSection(p *fpdf.Fpdf, facts []models.CaseFact, evidenceItems []services.EvidenceResponse) (int, int) {
	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "Case Facts", 0)

	if len(facts) == 0 {
		p.SetFont("DejaVu", "", fontSizeBody)
		p.SetTextColor(80, 80, 80)
		p.Cell(0, lineHeight, "No case facts recorded.")
		p.Ln(-1)
		return link, startPage
	}

	// Build evidence item_number lookup: evidenceItemID -> ItemNumber
	itemNumbers := make(map[string]string, len(evidenceItems))
	for _, item := range evidenceItems {
		itemNumbers[item.EvidenceItemID] = item.ItemNumber
	}

	// Columns: Type | Label | Value | Evidence Item | Notes
	// bodyWidth = 180mm
	colWidths := []float64{28, 38, 50, 24, 40}
	headers := []string{"Type", "Label", "Value", "Evidence Item", "Notes"}

	rows := make([][]string, len(facts))
	for i, f := range facts {
		evLabel := "Case Level"
		if f.EvidenceItemID != nil {
			if num, ok := itemNumbers[*f.EvidenceItemID]; ok && num != "" {
				evLabel = num
			}
		}
		rows[i] = []string{
			formatFactType(f.Type),
			f.Label,
			f.Value,
			evLabel,
			f.Notes,
		}
	}

	DrawTable(p, headers, colWidths, rows, map[string]CellStyle{})
	return link, startPage
}

// formatFactType converts a snake_case fact type to a display-formatted string.
// Known abbreviations are fully uppercased; other words are title-cased.
func formatFactType(t string) string {
	if t == "user_agent" {
		return "User-Agent"
	}
	acronyms := map[string]string{
		"ip":  "IP",
		"mac": "MAC",
		"os":  "OS",
		"sid": "SID",
		"url": "URL",
	}
	parts := strings.Split(t, "_")
	for i, p := range parts {
		if upper, ok := acronyms[strings.ToLower(p)]; ok {
			parts[i] = upper
		} else if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

// BuildMasterNotesSection renders the Master Notes section.
func BuildMasterNotesSection(p *fpdf.Fpdf, blocks []services.NoteBlockResponse, rawBlockMap map[string]models.NoteBlock, verifyMap map[string]verify.BlockResult) (int, int) {
	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "Master Notes", 0)

	for _, block := range blocks {
		renderBlockHeader(p, block, rawBlockMap, verifyMap)
		RenderMarkdown(p, block.Content)
		separator(p)
	}
	return link, startPage
}

func renderBlockHeader(p *fpdf.Fpdf, block services.NoteBlockResponse, rawBlockMap map[string]models.NoteBlock, verifyMap map[string]verify.BlockResult) {
	// Top rule
	p.SetDrawColor(180, 180, 180)
	p.SetLineWidth(0.3)
	y := p.GetY()
	p.Line(marginLeft, y, marginLeft+bodyWidth, y)
	p.Ln(3)

	const labelW = 45.0

	renderLabelValue(p, "Block ID:", block.BlockID, labelW)
	renderLabelValue(p, "Committed:", block.CreatedAt, labelW)

	// Full verification hash in Courier 8pt; no truncation
	p.SetFont("DejaVu", "", fontSizeSm)
	p.SetTextColor(30, 30, 30)
	p.SetX(marginLeft)
	p.Cell(labelW, lineHeight, "Verification Hash:")
	p.SetFont("DejaVu", "", 8)
	p.SetTextColor(30, 30, 30)
	p.MultiCell(bodyWidth-labelW, lineHeight, block.ContentHash, "", "L", false)

	// Verification status driven by the precomputed verify.BlockResult.
	// Falls back to block.Verified when the block is absent from the map.
	verifyLabel := "VERIFIED"
	vR, vG, vB := 0, 140, 0
	if vbr, ok := verifyMap[block.BlockID]; ok {
		switch vbr.Verdict {
		case verify.VerdictTampered:
			verifyLabel = "TAMPERED - " + vbr.Detail
			vR, vG, vB = 180, 0, 0
		case verify.VerdictChainBreak:
			verifyLabel = "CHAIN BREAK - " + vbr.Detail
			vR, vG, vB = 180, 0, 0
		}
	} else if !block.Verified {
		verifyLabel = "TAMPERED"
		vR, vG, vB = 180, 0, 0
	}
	p.SetFont("DejaVu", "", fontSizeSm)
	p.SetTextColor(30, 30, 30)
	p.SetX(marginLeft)
	p.Cell(labelW, lineHeight, "Verification:")
	p.SetTextColor(vR, vG, vB)
	p.Cell(bodyWidth-labelW, lineHeight, verifyLabel)
	p.Ln(-1)

	// Signing format, so a reader can tell which fields the signature covers.
	if block.PayloadVersion > 0 {
		p.SetFont("DejaVu", "", fontSizeSm)
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		p.Cell(labelW, lineHeight, "Signed as:")
		p.Cell(bodyWidth-labelW, lineHeight, fmt.Sprintf("note %d, payload version %d", block.Sequence, block.PayloadVersion))
		p.Ln(-1)
	}

	// Amendment info: both directions, so neither the original nor the
	// amendment can be read in the report without seeing the other exists.
	if block.AmendsBlockID != "" {
		p.SetFont("DejaVu", "", fontSizeSm)
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		p.Cell(labelW, lineHeight, "AMENDMENT:")
		target := "Amends block " + block.AmendsBlockID
		if block.AmendsSequence > 0 {
			target = fmt.Sprintf("Amends note %d (block %s)", block.AmendsSequence, block.AmendsBlockID)
		}
		p.MultiCell(bodyWidth-labelW, lineHeight, target, "", "L", false)
		if block.AmendReason != "" {
			p.SetX(marginLeft)
			p.Cell(labelW, lineHeight, "Reason:")
			p.MultiCell(bodyWidth-labelW, lineHeight, block.AmendReason, "", "L", false)
		}
	} else if raw, ok := rawBlockMap[block.BlockID]; ok && raw.AmendsBlockID != nil {
		p.SetFont("DejaVu", "", fontSizeSm)
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		p.Cell(labelW, lineHeight, "AMENDMENT:")
		p.Cell(bodyWidth-labelW, lineHeight, "Amends block: "+*raw.AmendsBlockID)
		p.Ln(-1)
	}
	if block.AmendedByBlockID != "" {
		p.SetFont("DejaVu", "", fontSizeSm)
		p.SetTextColor(150, 90, 0)
		p.SetX(marginLeft)
		p.Cell(labelW, lineHeight, "AMENDED:")
		p.MultiCell(bodyWidth-labelW, lineHeight, fmt.Sprintf(
			"Amended by note %d on %s. This is the original text, kept unchanged.",
			block.AmendedBySequence, block.AmendedAt), "", "L", false)
	}

	p.SetFont("DejaVu", "", fontSizeBody)
	p.SetTextColor(30, 30, 30)
	p.Ln(2)
}

// BuildEvidenceSection renders the Evidence Items section.
func BuildEvidenceSection(p *fpdf.Fpdf, evidenceItems []services.EvidenceResponse, evidenceBlockMap map[string][]services.NoteBlockResponse, rawBlockMap map[string]models.NoteBlock, evidenceIndex map[string]string, verifyMap map[string]verify.BlockResult) (int, int) {
	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "Evidence Items", 0)

	for _, item := range evidenceItems {
		eNum := evidenceIndex[item.EvidenceItemID]
		subHeading(p, eNum+" -- "+item.Name)

		// Metadata as clean label/value rows
		const labelW = 50.0
		metaRows := [][]string{
			{"Item Number:", eNum},
			{"Type:", item.EvidenceType},
			{"Acquisition Hash:", item.ContentHash},
			{"Current Status:", item.Status},
			{"Created At:", item.CreatedAt},
		}
		if item.CurrentLocation != "" {
			metaRows = append(metaRows, []string{"Current Location:", item.CurrentLocation})
		}
		if item.ArchiveLocation != "" {
			metaRows = append(metaRows, []string{"Archive Location:", item.ArchiveLocation})
		}
		for _, row := range metaRows {
			renderLabelValue(p, row[0], row[1], labelW)
		}
		p.Ln(4)

		// Custody log
		if len(item.CustodyLog) > 0 {
			p.SetFont("DejaVu", "", fontSizeBody)
			p.SetTextColor(30, 30, 30)
			p.Cell(0, lineHeight, "Chain of Custody")
			p.Ln(-1)
			p.Ln(2)
			custodyRows := make([][]string, len(item.CustodyLog))
			for i, c := range item.CustodyLog {
				custodyRows[i] = []string{c.Timestamp, c.Action, c.Description}
			}
			DrawTable(p,
				[]string{"Timestamp", "Action", "Notes"},
				[]float64{50, 40, bodyWidth - 90},
				custodyRows,
				map[string]CellStyle{},
			)
		}

		// Note blocks
		blocks := evidenceBlockMap[item.EvidenceItemID]
		if len(blocks) > 0 {
			p.SetFont("DejaVu", "", fontSizeBody)
			p.SetTextColor(30, 30, 30)
			p.Cell(0, lineHeight, "Note Blocks")
			p.Ln(-1)
			p.Ln(2)
			for _, block := range blocks {
				renderBlockHeader(p, block, rawBlockMap, verifyMap)
				RenderMarkdown(p, block.Content)
				separator(p)
			}
		}

		p.Ln(6)
	}
	return link, startPage
}

var (
	iocTableHeaders = []string{"Type", "Value (Defanged)", "Status", "Evidence", "Blocks"}
	// Sums to bodyWidth (180). DrawTableMonospace wraps every cell through
	// MultiCell, so long Evidence and Blocks lists grow the row instead of
	// being cut off.
	iocTableWidths = []float64{20, 70, 24, 30, 36}
)

// BuildIOCSection renders the IOC Summary section, one row per indicator.
// Returns the TOC link id and the section's start page.
func BuildIOCSection(p *fpdf.Fpdf, indicators []ioc.Indicator, seqByBlock map[string]int, evidenceIndex map[string]string) (int, int) {
	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "IOC Summary", 0)

	groups := buildIOCTableRows(indicators, seqByBlock, evidenceIndex)
	if groups.MissingBlocks > 0 {
		log.Printf("PDF export: %d IOC occurrence(s) reference blocks not in the chain; left out of the Blocks column", groups.MissingBlocks)
	}

	drawIOCTable(p, "Confirmed and Detected IOCs", "No confirmed or detected IOCs.", groups.Active, false)
	drawIOCTable(p, "Promoted to Case Facts", "No IOCs promoted to case facts.", groups.Promoted, false)
	drawIOCTable(p, "Dismissed (False Positives)", "No dismissed IOCs.", groups.Dismissed, true)
	return link, startPage
}

func drawIOCTable(p *fpdf.Fpdf, title, emptyText string, rows [][]string, gray bool) {
	subHeading(p, title)
	if len(rows) == 0 {
		p.SetFont("DejaVu", "", fontSizeBody)
		p.SetTextColor(80, 80, 80)
		p.Cell(0, lineHeight, emptyText)
		p.Ln(-1)
		p.Ln(4)
		return
	}
	styles := make(map[string]CellStyle)
	if gray {
		for i := range rows {
			for col := range iocTableHeaders {
				styles[cellKey(i, col)] = CellStyle{120, 120, 120}
			}
		}
	}
	DrawTableMonospace(p, iocTableHeaders, iocTableWidths, rows, styles)
}

// iocTableGroups holds the rows for the three IOC sub-tables.
type iocTableGroups struct {
	Active    [][]string // confirmed and detected
	Promoted  [][]string
	Dismissed [][]string
	// MissingBlocks counts occurrences whose block is not in seqByBlock.
	MissingBlocks int
}

// buildIOCTableRows splits indicators by status and builds one row per
// indicator. Active rows put confirmed before detected; every table is then
// ordered by indicator created_at ascending.
func buildIOCTableRows(indicators []ioc.Indicator, seqByBlock map[string]int, evidenceIndex map[string]string) iocTableGroups {
	var active, promoted, dismissed []ioc.Indicator
	for _, ind := range indicators {
		switch ind.Status {
		case ioc.IOCStatusPromoted:
			promoted = append(promoted, ind)
		case ioc.IOCStatusFalsePositive:
			dismissed = append(dismissed, ind)
		default:
			active = append(active, ind)
		}
	}

	statusRank := func(s ioc.IOCStatus) int {
		if s == ioc.IOCStatusConfirmed {
			return 0
		}
		return 1
	}
	sort.SliceStable(active, func(i, j int) bool {
		ri, rj := statusRank(active[i].Status), statusRank(active[j].Status)
		if ri != rj {
			return ri < rj
		}
		return active[i].CreatedAt < active[j].CreatedAt
	})
	byCreated := func(s []ioc.Indicator) {
		sort.SliceStable(s, func(i, j int) bool { return s[i].CreatedAt < s[j].CreatedAt })
	}
	byCreated(promoted)
	byCreated(dismissed)

	var g iocTableGroups
	toRows := func(s []ioc.Indicator) [][]string {
		rows := make([][]string, 0, len(s))
		for _, ind := range s {
			evidence, blocks, missing := iocPlaces(ind.Occurrences, seqByBlock, evidenceIndex)
			g.MissingBlocks += missing
			rows = append(rows, []string{
				string(ind.Type),
				ioc.Defang(ind.Value, ind.Type),
				string(ind.Status),
				evidence,
				blocks,
			})
		}
		return rows
	}
	g.Active = toRows(active)
	g.Promoted = toRows(promoted)
	g.Dismissed = toRows(dismissed)
	return g
}

// iocPlaces returns the Evidence cell (distinct places in order of first
// appearance, "Master" for Master Notes) and the Blocks cell (distinct chain
// sequence numbers, ascending), plus how many occurrences had no sequence.
func iocPlaces(occs []ioc.Occurrence, seqByBlock map[string]int, evidenceIndex map[string]string) (string, string, int) {
	var places []string
	seenPlace := make(map[string]bool)
	var seqs []int
	seenSeq := make(map[int]bool)
	missing := 0
	for _, o := range occs {
		place := "Master"
		if o.EvidenceItemID != nil {
			place = *o.EvidenceItemID
			if n, ok := evidenceIndex[place]; ok {
				place = n
			}
		}
		if !seenPlace[place] {
			seenPlace[place] = true
			places = append(places, place)
		}

		seq, ok := seqByBlock[o.BlockID]
		if !ok {
			missing++
			continue
		}
		if !seenSeq[seq] {
			seenSeq[seq] = true
			seqs = append(seqs, seq)
		}
	}
	sort.Ints(seqs)
	nums := make([]string, len(seqs))
	for i, n := range seqs {
		nums[i] = strconv.Itoa(n)
	}
	return strings.Join(places, ", "), strings.Join(nums, ", "), missing
}

// BuildTimelineSection renders the Timeline section as record blocks.
func BuildTimelineSection(p *fpdf.Fpdf, entries []models.TimelineEntry, evidenceIndex map[string]string) (int, int) {
	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "Timeline", 0)

	if len(entries) == 0 {
		p.SetFont("DejaVu", "", fontSizeBody)
		p.SetTextColor(80, 80, 80)
		p.Cell(0, lineHeight, "No timeline entries.")
		p.Ln(-1)
		return link, startPage
	}

	sorted := make([]models.TimelineEntry, len(entries))
	copy(sorted, entries)
	timeline.Sort(sorted)

	for i, e := range sorted {
		// Page overflow check
		if p.GetY() > pageHeight-marginBottom-30 {
			p.AddPage()
		}

		tzDisplay := ""
		if e.DisplayTimezone != nil {
			tzDisplay = *e.DisplayTimezone
		}
		source := "Case Level"
		if e.EvidenceItemID != nil {
			if label, ok := evidenceIndex[*e.EvidenceItemID]; ok {
				source = label
			}
		}

		// Line 1: Timestamp (bold) -- Source
		p.SetFont("DejaVu", "", fontSizeBody)
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		tsW := p.GetStringWidth(e.Timestamp) + 4
		p.Cell(tsW, lineHeight, e.Timestamp)
		p.SetFont("DejaVu", "", fontSizeBody)
		p.SetTextColor(80, 80, 80)
		p.Cell(0, lineHeight, "-- "+source)
		p.Ln(-1)

		// Original input, when it was entered with a UTC offset
		if e.TimestampAsEntered != nil {
			p.SetFont("DejaVu", "", 9)
			p.SetTextColor(80, 80, 80)
			p.SetX(marginLeft)
			p.Cell(0, lineHeight, "Entered as: "+*e.TimestampAsEntered)
			p.Ln(-1)
		}

		// Secondary TZ if present
		if tzDisplay != "" {
			p.SetFont("DejaVu", "", 9)
			p.SetTextColor(80, 80, 80)
			p.SetX(marginLeft)
			p.Cell(0, lineHeight, tzDisplay)
			p.Ln(-1)
		}

		// Event description
		p.SetFont("DejaVu", "", fontSizeBody)
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, e.EventDescription, "", "L", false)

		// Investigator notes if present
		if e.InvestigatorNotes != "" {
			p.SetFont("DejaVu", "", fontSizeSm)
			p.SetTextColor(30, 30, 30)
			p.SetX(marginLeft + 5)
			p.Cell(20, lineHeight, "Notes:")
			p.SetFont("DejaVu", "", fontSizeSm)
			p.SetTextColor(30, 30, 30)
			p.MultiCell(bodyWidth-25, lineHeight, e.InvestigatorNotes, "", "L", false)
		}

		// Thin rule between entries
		if i < len(sorted)-1 {
			p.Ln(2)
			y := p.GetY()
			p.SetDrawColor(200, 200, 200)
			p.SetLineWidth(0.3)
			p.Line(marginLeft, y, marginLeft+bodyWidth, y)
			p.Ln(3)
		}
	}
	p.Ln(4)
	return link, startPage
}

// BuildTaskListSection renders the Task List section as record blocks.
func BuildTaskListSection(p *fpdf.Fpdf, tasks []models.Task, evidenceItems []services.EvidenceResponse, evidenceIndex map[string]string) (int, int) {
	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "Task List", 0)

	if len(tasks) == 0 {
		p.SetFont("DejaVu", "", fontSizeBody)
		p.SetTextColor(80, 80, 80)
		p.Cell(0, lineHeight, "No tasks.")
		p.Ln(-1)
		return link, startPage
	}

	// Build ordered evidence list: case level first, then E001, E002...
	type group struct {
		label  string
		itemID string
	}
	groups := []group{{"Case Level", ""}}
	sortedEvid := make([]services.EvidenceResponse, len(evidenceItems))
	copy(sortedEvid, evidenceItems)
	sort.Slice(sortedEvid, func(i, j int) bool {
		return sortedEvid[i].CreatedAt < sortedEvid[j].CreatedAt
	})
	for _, item := range sortedEvid {
		label := evidenceIndex[item.EvidenceItemID]
		if label == "" {
			label = item.EvidenceItemID
		}
		groups = append(groups, group{label + " -- " + item.Name, item.EvidenceItemID})
	}

	statusOrder := map[models.TaskStatus]int{
		models.TaskStatusOpen:          0,
		models.TaskStatusInProgress:    1,
		models.TaskStatusBlocked:       2,
		models.TaskStatusComplete:      3,
		models.TaskStatusNotApplicable: 4,
	}

	for _, g := range groups {
		var groupTasks []models.Task
		for _, t := range tasks {
			if g.itemID == "" && t.EvidenceItemID == nil {
				groupTasks = append(groupTasks, t)
			} else if g.itemID != "" && t.EvidenceItemID != nil && *t.EvidenceItemID == g.itemID {
				groupTasks = append(groupTasks, t)
			}
		}
		if len(groupTasks) == 0 {
			continue
		}

		subHeading(p, g.label)

		sort.Slice(groupTasks, func(i, j int) bool {
			oi := statusOrder[groupTasks[i].Status]
			oj := statusOrder[groupTasks[j].Status]
			return oi < oj
		})

		const taskLabelW = 30.0

		for i, t := range groupTasks {
			if i > 0 {
				y := p.GetY()
				if groupTasks[i].Status != groupTasks[i-1].Status {
					// Heavier rule between status subgroups
					p.SetDrawColor(120, 120, 120)
					p.SetLineWidth(0.5)
				} else {
					// Thin rule between tasks within same status
					p.SetDrawColor(200, 200, 200)
					p.SetLineWidth(0.3)
				}
				p.Line(marginLeft, y, marginLeft+bodyWidth, y)
				p.Ln(3)
			}

			// Page overflow check
			if p.GetY() > pageHeight-marginBottom-25 {
				p.AddPage()
			}

			// Task: label (bold 10pt) + title (normal 10pt) on same line
			p.SetFont("DejaVu", "", fontSizeBody)
			p.SetTextColor(30, 30, 30)
			p.SetX(marginLeft)
			p.Cell(taskLabelW, lineHeight, "Task:")
			p.SetFont("DejaVu", "", fontSizeBody)
			p.MultiCell(bodyWidth-taskLabelW, lineHeight, t.Title, "", "L", false)

			// Status: always shown (bold 9pt label + normal 9pt value)
			p.SetFont("DejaVu", "", 9)
			p.SetTextColor(30, 30, 30)
			p.SetX(marginLeft)
			p.Cell(taskLabelW, lineHeight, "Status:")
			p.SetFont("DejaVu", "", 9)
			p.Cell(0, lineHeight, string(t.Status))
			p.Ln(-1)

			// Description: omit row if empty
			if t.Description != "" {
				p.SetFont("DejaVu", "", 9)
				p.SetTextColor(30, 30, 30)
				p.SetX(marginLeft)
				p.Cell(taskLabelW, lineHeight, "Description:")
				p.SetFont("DejaVu", "", 9)
				p.MultiCell(bodyWidth-taskLabelW, lineHeight, t.Description, "", "L", false)
			}

			// Completed: show only when status is Complete
			if t.CompletedAt != nil && *t.CompletedAt != "" {
				p.SetFont("DejaVu", "", 9)
				p.SetTextColor(30, 30, 30)
				p.SetX(marginLeft)
				p.Cell(taskLabelW, lineHeight, "Completed:")
				p.SetFont("DejaVu", "", 9)
				p.Cell(0, lineHeight, *t.CompletedAt)
				p.Ln(-1)
			}

			// Linked blocks if present
			if len(t.LinkedBlocks) > 0 {
				p.SetFont("DejaVu", "", 9)
				p.SetTextColor(30, 30, 30)
				p.SetX(marginLeft)
				p.Cell(taskLabelW, lineHeight, "Linked blocks:")
				p.Ln(-1)
				for _, lb := range t.LinkedBlocks {
					p.SetFont("DejaVu", "", 8)
					p.SetTextColor(30, 30, 30)
					p.SetX(marginLeft + 5)
					p.Cell(0, lineHeight, "Committed "+lb.CommittedAt+" -- Block "+lb.BlockID)
					p.Ln(-1)
				}
			}
		}
		p.Ln(6)
	}
	return link, startPage
}

// receiptLine is the chain receipt sentence for the report and whether it
// reports a failure. "" when no receipt was looked at.
func receiptLine(result verify.Result) (string, bool) {
	switch result.ReceiptStatus {
	case verify.ReceiptOK:
		return "Chain receipt: " + result.ReceiptDetail, false
	case verify.ReceiptFailed:
		return "Chain receipt: FAILED. " + result.ReceiptDetail, true
	case verify.ReceiptNone:
		return "Chain receipt: none. " + result.ReceiptDetail, false
	}
	return "", false
}

// BuildChainVerificationSection renders the Chain Verification section.
func BuildChainVerificationSection(p *fpdf.Fpdf, result verify.Result, keyFingerprint string) (int, int) {
	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "Chain Verification", 0)

	// Explanatory paragraph
	const chainExplanation = "Each committed note is decrypted and its content re-hashed and compared to the recorded hash. Its Ed25519 signature is verified over the signed payload. For payload version 1 that is the content hash, the previous note's content hash, the commit time and the block id. For payload version 2 it also covers the case, the note's number, the author, the evidence item, any amended note and reason, the images in the note, and the hash of the whole previous record. Each note's link to the one before it is also confirmed, and the chain is compared with the signed chain receipt, which records how many notes the case held when the last note was committed. A failed check means the stored record no longer matches what was committed."
	p.SetFont("DejaVu", "", fontSizeBody)
	p.SetTextColor(60, 60, 60)
	p.SetX(marginLeft)
	p.MultiCell(bodyWidth, lineHeight, chainExplanation, "", "L", false)
	p.Ln(4)

	// Summary line
	p.SetFont("DejaVu", "", fontSizeBody+1)
	if result.ChainIntact {
		p.SetTextColor(0, 140, 0)
		p.Cell(0, lineHeight+2, fmt.Sprintf("Chain intact: YES. %d block(s) verified.", result.TotalBlocks))
	} else {
		p.SetTextColor(220, 60, 60)
		summary := fmt.Sprintf(
			"Chain intact: NO. %d of %d block(s) failed verification. First failure: block %d.",
			result.FailedBlocks, result.TotalBlocks, result.FirstFailureSeq)
		if result.FailedBlocks == 0 {
			summary = fmt.Sprintf("Chain intact: NO. All %d block(s) verify, but the chain receipt does not match.", result.TotalBlocks)
		}
		p.Cell(0, lineHeight+2, summary)
	}
	p.Ln(-1)
	p.SetFont("DejaVu", "", fontSizeBody)
	if line, bad := receiptLine(result); line != "" {
		if bad {
			p.SetTextColor(220, 60, 60)
		} else {
			p.SetTextColor(30, 30, 30)
		}
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, line, "", "L", false)
	}
	mismatchNotes := result.MismatchNotes()
	if len(mismatchNotes) > 0 {
		p.Ln(2)
		p.SetTextColor(170, 90, 0)
		for _, note := range mismatchNotes {
			p.SetX(marginLeft)
			p.MultiCell(bodyWidth, lineHeight, "Chain receipt mismatch recorded: "+note, "", "L", false)
		}
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, verify.MismatchRecordsNotice, "", "L", false)
	}
	p.Ln(4)
	p.SetFont("DejaVu", "", fontSizeBody)
	p.SetTextColor(30, 30, 30)

	// The key the signatures above were checked against, so a reader can
	// compare it with the fingerprint of the key file they were given. The
	// report is not signed: the fingerprint identifies the key, it does not
	// prove this document.
	if keyFingerprint != "" {
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, "Examiner signing key fingerprint (SHA-256): "+keyFingerprint, "", "L", false)
		p.SetTextColor(60, 60, 60)
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, "The results in this section are the application's own check at the time of export. To check a case export independently, use the examiner's public key file and the dfnotes-verify program, and compare the fingerprint above with the one in the key file.", "", "L", false)
		p.SetTextColor(30, 30, 30)
		p.Ln(4)
	}

	// Table: Block # | Block ID | Committed At | Hash | Sig | Link | Verdict
	// Column widths total 180mm (bodyWidth).
	colWidths := []float64{12, 38, 36, 10, 14, 12, 16, 42}
	red := CellStyle{220, 60, 60}
	tableRows := make([][]string, len(result.Blocks))
	styles := make(map[string]CellStyle)

	for i, br := range result.Blocks {
		hashToken := "n/a"
		if br.HashChecked {
			if br.HashValid {
				hashToken = "PASS"
			} else {
				hashToken = "FAIL"
				styles[cellKey(i, 4)] = red
			}
		}

		sigToken := "PASS"
		if !br.SignatureValid {
			sigToken = "FAIL"
			styles[cellKey(i, 5)] = red
		}

		linkToken := "n/a"
		if !br.IsGenesis {
			if br.LinkValid {
				linkToken = "OK"
			} else {
				linkToken = "BROKEN"
				styles[cellKey(i, 6)] = red
			}
		}

		verdictToken := "VERIFIED"
		switch br.Verdict {
		case verify.VerdictTampered:
			verdictToken = "TAMPERED"
			styles[cellKey(i, 7)] = red
		case verify.VerdictChainBreak:
			verdictToken = "CHAIN BREAK"
			styles[cellKey(i, 7)] = red
		}

		blockIDDisplay := br.BlockID
		if len(blockIDDisplay) > 18 {
			blockIDDisplay = blockIDDisplay[:18]
		}

		tableRows[i] = []string{
			fmt.Sprintf("%d", br.Sequence),
			blockIDDisplay,
			br.CommittedAt,
			fmt.Sprintf("v%d", br.PayloadVersion),
			hashToken,
			sigToken,
			linkToken,
			verdictToken,
		}
	}

	DrawTableMonospace(p,
		[]string{"Block #", "Block ID", "Committed At", "Ver", "Hash", "Sig", "Link", "Verdict"},
		colWidths,
		tableRows,
		styles,
	)

	// Findings list
	p.Ln(2)
	p.SetFont("DejaVu", "", fontSizeBody)
	if result.FailedBlocks == 0 && result.ReceiptStatus == verify.ReceiptFailed {
		p.SetTextColor(220, 60, 60)
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, "Finding: the chain receipt does not match the notes above. "+result.ReceiptDetail, "", "L", false)
	} else if result.FailedBlocks > 0 {
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		p.Cell(0, lineHeight, "Findings:")
		p.Ln(-1)
		p.Ln(2)
		for _, br := range result.Blocks {
			if br.Verdict == verify.VerdictVerified {
				continue
			}
			verdictLabel := "TAMPERED"
			if br.Verdict == verify.VerdictChainBreak {
				verdictLabel = "CHAIN BREAK"
			}
			line := fmt.Sprintf("Block %d: %s - %s", br.Sequence, verdictLabel, br.Detail)
			p.SetFont("DejaVu", "", fontSizeBody)
			p.SetTextColor(220, 60, 60)
			p.SetX(marginLeft)
			p.MultiCell(bodyWidth, lineHeight, line, "", "L", false)
		}
	} else if len(mismatchNotes) > 0 {
		p.SetTextColor(170, 90, 0)
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, fmt.Sprintf("No block failed verification, but %d chain receipt mismatch record(s) are in this case. See the top of this section and read the note(s) named there.", len(mismatchNotes)), "", "L", false)
	} else {
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		p.Cell(0, lineHeight, "No anomalies detected.")
		p.Ln(-1)
	}
	p.SetTextColor(30, 30, 30)

	return link, startPage
}

// BuildAppendixImages renders Appendix A with embedded images. Returns (0, 0) if no images.
func BuildAppendixImages(p *fpdf.Fpdf, blocks []services.NoteBlockResponse, attachments map[string]*AttachmentInfo) (int, int) {
	// Collect images in chain order
	type imgRef struct {
		attachID  string
		blockID   string
		committed string
		filename  string
	}
	var images []imgRef

	for _, block := range blocks {
		found := extractAttachmentRefs(block.Content)
		for _, ref := range found {
			if _, ok := attachments[ref.id]; ok {
				images = append(images, imgRef{
					attachID:  ref.id,
					blockID:   block.BlockID,
					committed: block.CreatedAt,
					filename:  ref.alt,
				})
			}
		}
	}

	if len(images) == 0 {
		return 0, 0
	}

	p.AddPage()
	startPage := p.PageNo()
	link := sectionHeading(p, "Appendix A -- Images", 0)

	for idx, img := range images {
		info := attachments[img.attachID]
		label := fmt.Sprintf("Image %d from Block %s -- committed %s", idx+1, img.blockID, img.committed)

		p.SetFont("DejaVu", "", fontSizeSm)
		p.SetTextColor(30, 30, 30)
		p.SetX(marginLeft)
		p.MultiCell(bodyWidth, lineHeight, label, "", "L", false)
		p.Ln(2)

		imgType := contentTypeToFPDF(info.ContentType)
		if imgType == "" {
			p.SetFont("DejaVu", "", fontSizeSm)
			p.SetTextColor(180, 0, 0)
			p.Cell(0, lineHeight, "[Unsupported image format: "+info.ContentType+"]")
			p.Ln(-1)
			p.Ln(4)
			continue
		}

		imgName := fmt.Sprintf("img_%d_%s", idx, img.attachID)
		opts := fpdf.ImageOptions{ImageType: imgType}
		p.RegisterImageOptionsReader(imgName, opts, newBytesReader(info.Data))
		imgInfo := p.GetImageInfo(imgName)
		if imgInfo == nil {
			p.SetFont("DejaVu", "", fontSizeSm)
			p.SetTextColor(180, 0, 0)
			p.Cell(0, lineHeight, "[Could not load image]")
			p.Ln(-1)
			p.Ln(4)
			continue
		}

		// Scale to page width
		imgW := bodyWidth
		imgH := 0.0 // auto height
		if imgInfo.Width() > 0 {
			aspect := imgInfo.Height() / imgInfo.Width()
			imgH = imgW * aspect
		}

		// Page overflow check
		if p.GetY()+imgH+10 > pageHeight-marginBottom && imgH > 0 {
			p.AddPage()
		}

		p.ImageOptions(imgName, marginLeft, p.GetY(), imgW, imgH, false, opts, 0, "")
		p.Ln(imgH + 6)
		separator(p)
	}
	return link, startPage
}

type attachRef struct {
	id  string
	alt string
}

// extractAttachmentRefs scans markdown content for ![alt](attachment:ID) patterns.
func extractAttachmentRefs(content string) []attachRef {
	var refs []attachRef
	remaining := content
	for {
		start := strings.Index(remaining, "![")
		if start < 0 {
			break
		}
		rest := remaining[start+2:]
		altEnd := strings.Index(rest, "](")
		if altEnd < 0 {
			break
		}
		alt := rest[:altEnd]
		urlPart := rest[altEnd+2:]
		urlEnd := strings.Index(urlPart, ")")
		if urlEnd < 0 {
			break
		}
		url := urlPart[:urlEnd]
		if strings.HasPrefix(url, "attachment:") {
			id := strings.TrimPrefix(url, "attachment:")
			refs = append(refs, attachRef{id, alt})
		}
		remaining = remaining[start+2+altEnd+2+urlEnd+1:]
	}
	return refs
}

func contentTypeToFPDF(ct string) string {
	ct = strings.ToLower(ct)
	switch {
	case strings.Contains(ct, "png"):
		return "PNG"
	case strings.Contains(ct, "jpeg") || strings.Contains(ct, "jpg"):
		return "JPEG"
	case strings.Contains(ct, "gif"):
		return "GIF"
	default:
		return ""
	}
}
