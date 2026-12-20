package content

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func parsedToExisting(parsed *FopParsedChapter) ([]FopNode, []FopTableRow) {
	nodeIDs := make(map[string]uuid.UUID, len(parsed.Nodes))
	for _, node := range parsed.Nodes {
		nodeIDs[node.SourceID] = uuid.Must(uuid.NewV7())
	}
	nodes := make([]FopNode, 0, len(parsed.Nodes))
	for _, parsedNode := range parsed.Nodes {
		node := FopNode{
			ID: nodeIDs[parsedNode.SourceID], NodeType: parsedNode.NodeType, SourceID: parsedNode.SourceID,
			Code: parsedNode.Code, CodeOccurrence: parsedNode.CodeOccurrence, OrderIndex: parsedNode.OrderIndex,
			Heading: parsedNode.Heading, Title: parsedNode.Title, Text: parsedNode.Text, Kind: parsedNode.Kind,
			Caption: parsedNode.Caption, Columns: append([]FopColumn(nil), parsedNode.Columns...),
			PageStart: parsedNode.PageStart, PageEnd: parsedNode.PageEnd,
		}
		if parsedNode.ParentSourceID != "" {
			parentID := nodeIDs[parsedNode.ParentSourceID]
			node.ParentID = &parentID
		}
		nodes = append(nodes, node)
	}
	rowIDs := make(map[string]uuid.UUID, len(parsed.Rows))
	for _, row := range parsed.Rows {
		rowIDs[row.SourceID] = uuid.Must(uuid.NewV7())
	}
	rows := make([]FopTableRow, 0, len(parsed.Rows))
	for _, parsedRow := range parsed.Rows {
		row := FopTableRow{
			ID: rowIDs[parsedRow.SourceID], TableNodeID: nodeIDs[parsedRow.TableSourceID],
			SourceID: parsedRow.SourceID, RowType: parsedRow.RowType, Code: parsedRow.Code,
			Text: parsedRow.Text, Extra: append([]byte(nil), parsedRow.Extra...), OrderIndex: parsedRow.OrderIndex,
		}
		if parsedRow.ParentRowSourceID != "" {
			parentID := rowIDs[parsedRow.ParentRowSourceID]
			row.ParentRowID = &parentID
		}
		rows = append(rows, row)
	}

	return nodes, rows
}

func TestDiffFopChapterIdentical(t *testing.T) {
	parsed, err := ParseFopChapterFile([]byte(fopValidChapterJSON))
	if err != nil {
		t.Fatalf("разобрать файл: %v", err)
	}
	nodes, rows := parsedToExisting(parsed)
	diff := DiffFopChapter(nodes, rows, parsed)
	if !diff.Empty() {
		t.Fatalf("ожидались пустые различия, получено %+v", diff)
	}
}

func TestDiffFopChapterChanges(t *testing.T) {
	parsed, err := ParseFopChapterFile([]byte(fopValidChapterJSON))
	if err != nil {
		t.Fatalf("разобрать файл: %v", err)
	}
	nodes, rows := parsedToExisting(parsed)

	changed, err := ParseFopChapterFile([]byte(strings.Replace(fopValidChapterJSON, `"title": "Раздел"`, `"title": "Новый раздел"`, 1)))
	if err != nil {
		t.Fatalf("разобрать изменённый файл: %v", err)
	}
	changed.Nodes[1].OrderIndex = 9
	changed.Nodes[1].PageEnd = 7
	changed.Nodes[2].Text = "Изменённый текст"
	changed.Rows[1].Text = "Изменённый элемент"
	changed.Rows[2].OrderIndex = 5
	changed.Nodes = append(changed.Nodes, FopParsedNode{
		SourceID: "19.1.p2", ParentSourceID: "19.1", NodeType: FopNodeParagraph,
		OrderIndex: 4, Kind: FopParagraphBody, Text: "Новый абзац", PageStart: 3, PageEnd: 3,
	})
	changed.Rows = append(changed.Rows, FopParsedRow{
		SourceID: "r3", TableSourceID: "19.1.table.1", RowType: FopRowItem,
		Code: "3", Text: "Новая строка", OrderIndex: 3,
	})

	diff := DiffFopChapter(nodes, rows, changed)
	if len(diff.AddedNodes) != 1 || diff.AddedNodes[0].SourceID != "19.1.p2" {
		t.Fatalf("добавленные узлы = %+v", diff.AddedNodes)
	}
	if len(diff.AddedRows) != 1 || diff.AddedRows[0].SourceID != "r3" {
		t.Fatalf("добавленные строки = %+v", diff.AddedRows)
	}
	if len(diff.ChangedNodes) != 2 {
		t.Fatalf("изменённые узлы = %+v", diff.ChangedNodes)
	}
	var sectionChanges, paragraphChanges []string
	for _, item := range diff.ChangedNodes {
		switch item.SourceID {
		case "19.1":
			sectionChanges = item.Changes
		case "19.1.p1":
			paragraphChanges = item.Changes
		}
	}
	for _, want := range []string{"название", "порядок", "страницы"} {
		if !containsString(sectionChanges, want) {
			t.Fatalf("в изменениях раздела %v нет %q", sectionChanges, want)
		}
	}
	if !containsString(paragraphChanges, "текст") {
		t.Fatalf("в изменениях абзаца %v нет текста", paragraphChanges)
	}
	if len(diff.ChangedRows) != 2 {
		t.Fatalf("изменённые строки = %+v", diff.ChangedRows)
	}

	removed := *changed
	removed.Nodes = append([]FopParsedNode(nil), changed.Nodes[:len(changed.Nodes)-1]...)
	removed.Rows = []FopParsedRow{changed.Rows[0], changed.Rows[1]}
	removedDiff := DiffFopChapter(nodes, rows, &removed)
	if len(removedDiff.RemovedNodes) != 0 {
		// В исходном дереве нет 19.1.p2, поэтому удалённых быть не должно.
		t.Fatalf("удалённые узлы = %+v", removedDiff.RemovedNodes)
	}
	if len(removedDiff.RemovedRows) == 0 {
		t.Fatal("ожидались удалённые строки")
	}
}

func TestParseFopHashChangesWithContent(t *testing.T) {
	first, err := ParseFopChapterFile([]byte(fopValidChapterJSON))
	if err != nil {
		t.Fatalf("разобрать файл: %v", err)
	}
	second, err := ParseFopChapterFile([]byte(strings.Replace(fopValidChapterJSON, "Обычный текст", "Другой текст", 1)))
	if err != nil {
		t.Fatalf("разобрать изменённый файл: %v", err)
	}
	if string(first.Hash) == string(second.Hash) {
		t.Fatal("хеш должен меняться при изменении дерева")
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}

	return false
}
