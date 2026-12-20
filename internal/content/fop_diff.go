package content

import (
	"bytes"
	"encoding/json"

	"github.com/google/uuid"
)

// DiffFopChapter сравнивает сохранённую главу с новым файлом по source_id.
func DiffFopChapter(existingNodes []FopNode, existingRows []FopTableRow, incoming *FopParsedChapter) FopDiff {
	var diff FopDiff

	existingNodesBySource := make(map[string]FopNode, len(existingNodes))
	nodeSourceByID := make(map[uuid.UUID]string, len(existingNodes))
	for _, node := range existingNodes {
		existingNodesBySource[node.SourceID] = node
		nodeSourceByID[node.ID] = node.SourceID
	}
	incomingNodeIDs := make(map[string]struct{}, len(incoming.Nodes))
	for _, node := range incoming.Nodes {
		incomingNodeIDs[node.SourceID] = struct{}{}
		old, ok := existingNodesBySource[node.SourceID]
		if !ok {
			diff.AddedNodes = append(diff.AddedNodes, FopDiffItem{
				SourceID: node.SourceID, Kind: string(node.NodeType), Code: node.Code, Title: fopNodeDisplayTitle(node.Title, node.Heading, node.Caption, node.Text),
			})
			continue
		}
		changes := compareFopNode(old, node, nodeSourceByID)
		if len(changes) > 0 {
			diff.ChangedNodes = append(diff.ChangedNodes, FopDiffItem{
				SourceID: node.SourceID, Kind: string(node.NodeType), Code: node.Code,
				Title: fopNodeDisplayTitle(node.Title, node.Heading, node.Caption, node.Text), Changes: changes,
			})
		}
	}
	for _, node := range existingNodes {
		if _, ok := incomingNodeIDs[node.SourceID]; ok {
			continue
		}
		diff.RemovedNodes = append(diff.RemovedNodes, FopDiffItem{
			SourceID: node.SourceID, Kind: string(node.NodeType), Code: node.Code,
			Title: fopNodeDisplayTitle(node.Title, node.Heading, node.Caption, node.Text),
		})
	}

	existingRowsBySource := make(map[string]FopTableRow, len(existingRows))
	rowSourceByID := make(map[uuid.UUID]string, len(existingRows))
	for _, row := range existingRows {
		existingRowsBySource[row.SourceID] = row
		rowSourceByID[row.ID] = row.SourceID
	}
	incomingRowIDs := make(map[string]struct{}, len(incoming.Rows))
	for _, row := range incoming.Rows {
		incomingRowIDs[row.SourceID] = struct{}{}
		old, ok := existingRowsBySource[row.SourceID]
		if !ok {
			diff.AddedRows = append(diff.AddedRows, FopDiffItem{
				SourceID: row.SourceID, Kind: string(row.RowType), Code: row.Code, Title: row.Text,
			})
			continue
		}
		changes := compareFopRow(old, row, rowSourceByID)
		if len(changes) > 0 {
			diff.ChangedRows = append(diff.ChangedRows, FopDiffItem{
				SourceID: row.SourceID, Kind: string(row.RowType), Code: row.Code, Title: row.Text, Changes: changes,
			})
		}
	}
	for _, row := range existingRows {
		if _, ok := incomingRowIDs[row.SourceID]; ok {
			continue
		}
		diff.RemovedRows = append(diff.RemovedRows, FopDiffItem{
			SourceID: row.SourceID, Kind: string(row.RowType), Code: row.Code, Title: row.Text,
		})
	}

	return diff
}

func fopNodeDisplayTitle(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}

func compareFopNode(old FopNode, incoming FopParsedNode, nodeSourceByID map[uuid.UUID]string) []string {
	changes := make([]string, 0)
	if old.NodeType != incoming.NodeType {
		changes = append(changes, "тип")
	}
	if parentSourceID(old.ParentID, nodeSourceByID) != incoming.ParentSourceID {
		changes = append(changes, "родитель")
	}
	if old.Code != incoming.Code {
		changes = append(changes, "код")
	}
	if !optionalIntEqual(old.CodeOccurrence, incoming.CodeOccurrence) {
		changes = append(changes, "повторение кода")
	}
	if old.OrderIndex != incoming.OrderIndex {
		changes = append(changes, "порядок")
	}
	if old.Heading != incoming.Heading {
		changes = append(changes, "заголовок")
	}
	if old.Title != incoming.Title {
		changes = append(changes, "название")
	}
	if old.Text != incoming.Text {
		changes = append(changes, "текст")
	}
	if old.Kind != incoming.Kind {
		changes = append(changes, "вид абзаца")
	}
	if old.Caption != incoming.Caption {
		changes = append(changes, "подпись")
	}
	if !fopColumnsEqual(old.Columns, incoming.Columns) {
		changes = append(changes, "колонки")
	}
	if old.PageStart != incoming.PageStart || old.PageEnd != incoming.PageEnd {
		changes = append(changes, "страницы")
	}

	return changes
}

func compareFopRow(old FopTableRow, incoming FopParsedRow, rowSourceByID map[uuid.UUID]string) []string {
	changes := make([]string, 0)
	if old.RowType != incoming.RowType {
		changes = append(changes, "тип строки")
	}
	if parentSourceID(old.ParentRowID, rowSourceByID) != incoming.ParentRowSourceID {
		changes = append(changes, "родительская строка")
	}
	if old.Code != incoming.Code {
		changes = append(changes, "код")
	}
	if old.Text != incoming.Text {
		changes = append(changes, "текст")
	}
	if !jsonEqual(old.Extra, incoming.Extra) {
		changes = append(changes, "дополнительные колонки")
	}
	if old.OrderIndex != incoming.OrderIndex {
		changes = append(changes, "порядок")
	}

	return changes
}

func parentSourceID(parentID *uuid.UUID, sourceByID map[uuid.UUID]string) string {
	if parentID == nil {
		return ""
	}

	return sourceByID[*parentID]
}

func optionalIntEqual(left, right *int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}

	return *left == *right
}

func fopColumnsEqual(left, right []FopColumn) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}

	return true
}

func jsonEqual(left, right json.RawMessage) bool {
	normalizedLeft := normalizeFopJSON(left)
	normalizedRight := normalizeFopJSON(right)
	return bytes.Equal(normalizedLeft, normalizedRight)
}

func normalizeFopJSON(raw json.RawMessage) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return trimmed
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return trimmed
	}

	return encoded
}
