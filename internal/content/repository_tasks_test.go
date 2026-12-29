package content

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type taskScanRow struct {
	id                 uuid.UUID
	examYearID         uuid.UUID
	kimNumberID        uuid.UUID
	topicID            *uuid.UUID
	kesElementID       *uuid.UUID
	difficulty         Difficulty
	statementMD        string
	statementRaw       string
	answerSpec         []byte
	answerDisplay      string
	reference          string
	source             string
	sourceRef          string
	status             Status
	isPublic           bool
	contentHash        []byte
	version            int
	createdBy          *uuid.UUID
	createdAt          time.Time
	updatedAt          time.Time
	externalID         string
	externalURL        string
	hasPublishedRubric bool
	topicIsSubtopic    bool
	hasKimSubtopics    bool
	aiFillErrorStep    string
	aiFillErrorMessage string
	aiFillFailedAt     *time.Time
	kimChangedAt       *time.Time
	previousKimNumber  *int
}

func (r taskScanRow) Scan(dest ...any) error {
	values := []any{
		r.id, r.examYearID, r.kimNumberID, r.topicID, r.kesElementID, r.difficulty,
		r.statementMD, r.statementRaw, r.answerSpec, r.answerDisplay, r.reference,
		r.source, r.sourceRef, r.status, r.isPublic, r.contentHash, r.version,
		r.createdBy, r.createdAt, r.updatedAt, r.externalID, r.externalURL,
		r.hasPublishedRubric, r.topicIsSubtopic, r.hasKimSubtopics,
		r.aiFillErrorStep, r.aiFillErrorMessage, r.aiFillFailedAt, r.kimChangedAt, r.previousKimNumber,
	}
	if len(dest) != len(values) {
		return fmt.Errorf("ожидалось %d столбцов, получено %d", len(values), len(dest))
	}
	for index := range dest {
		reflect.ValueOf(dest[index]).Elem().Set(reflect.ValueOf(values[index]))
	}

	return nil
}

func TestScanTaskCopiesTopicIndicators(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	row := taskScanRow{
		id: uuid.Must(uuid.NewV7()), examYearID: uuid.Must(uuid.NewV7()), kimNumberID: uuid.Must(uuid.NewV7()),
		topicID: &topicID, difficulty: DifficultyEasy, statementMD: "Условие", answerSpec: []byte(`{"kind":"number"}`),
		source: "seed", status: StatusDraft, contentHash: []byte{1}, version: 1,
		createdAt: time.Now(), updatedAt: time.Now(), hasPublishedRubric: true,
		topicIsSubtopic: true, hasKimSubtopics: true,
	}

	task, err := scanTask(row)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !task.TopicIsSubtopic || !task.HasKimSubtopics {
		t.Fatalf("признаки темы не прочитаны: %+v", task)
	}
	if task.TopicID == nil || *task.TopicID != topicID || string(task.AnswerSpec) != `{"kind":"number"}` {
		t.Fatalf("поля задания прочитаны неверно: %+v", task)
	}
}

func TestScanTaskCopiesAIFillMarks(t *testing.T) {
	failedAt := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	changedAt := failedAt.Add(time.Hour)
	previous := 7
	row := taskScanRow{
		id: uuid.Must(uuid.NewV7()), examYearID: uuid.Must(uuid.NewV7()), kimNumberID: uuid.Must(uuid.NewV7()),
		difficulty: DifficultyEasy, statementMD: "Условие", answerSpec: []byte(`{"kind":"number"}`),
		source: "seed", status: StatusDraft, contentHash: []byte{1}, version: 1,
		createdAt: failedAt, updatedAt: failedAt,
		aiFillErrorStep: TaskAIFillStepIllustrations, aiFillErrorMessage: "нет рисунка",
		aiFillFailedAt: &failedAt, kimChangedAt: &changedAt, previousKimNumber: &previous,
	}

	task, err := scanTask(row)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if task.AIFillErrorStep != TaskAIFillStepIllustrations || task.AIFillErrorMessage != "нет рисунка" ||
		task.AIFillFailedAt == nil || !task.AIFillFailedAt.Equal(failedAt) ||
		task.KimChangedAt == nil || !task.KimChangedAt.Equal(changedAt) ||
		task.PreviousKimNumber == nil || *task.PreviousKimNumber != previous {
		t.Fatalf("метки AI-заполнения прочитаны неверно: %+v", task)
	}
}

func TestTaskColumnsIncludeAIFillMarks(t *testing.T) {
	for _, fragment := range []string{
		"SELECT m.error_step",
		"SELECT m.error_message",
		"SELECT m.failed_at",
		"SELECT m.kim_changed_at",
		"SELECT m.previous_kim_number",
		"FROM content.task_ai_fill_marks m",
	} {
		if !strings.Contains(taskColumns, fragment) {
			t.Fatalf("выборка заданий не содержит %q", fragment)
		}
	}
}

func TestTaskColumnsIncludeTopicIndicators(t *testing.T) {
	for _, fragment := range []string{
		"tp.node_type = 'subtopic'",
		"FROM content.kim_topics kt",
		"ktp.node_type = 'subtopic'",
		"ktp.exam_id = kt_year.exam_id",
	} {
		if !strings.Contains(taskColumns, fragment) {
			t.Fatalf("выборка заданий не содержит %q", fragment)
		}
	}
	if !strings.Contains(listTasksQuery, taskColumns) || !strings.Contains(listTasksPageQuery, taskColumns) {
		t.Fatal("списковые запросы должны использовать общую выборку заданий")
	}
}

func TestListTaskTopicCandidatesQueryFiltersSubtopicAndTrack(t *testing.T) {
	for _, fragment := range []string{
		"FROM content.kim_topics kt",
		"JOIN content.topics t ON t.id = kt.topic_id",
		"t.node_type = 'subtopic'",
		"t.exam_id = $2",
		"LEFT JOIN content.topics parent ON parent.id = t.parent_id",
		"LEFT JOIN content.topics section ON section.id = parent.parent_id",
	} {
		if !strings.Contains(listTaskTopicCandidatesQuery, fragment) {
			t.Fatalf("запрос кандидатов не содержит %q", fragment)
		}
	}
}

func TestListExamTopicsQueryOrdersRubricator(t *testing.T) {
	for _, fragment := range []string{
		"FROM content.topics",
		"WHERE exam_id = $1",
		"ORDER BY order_index, code, id",
	} {
		if !strings.Contains(listExamTopicsQuery, fragment) {
			t.Fatalf("запрос тем трека не содержит %q", fragment)
		}
	}
}

func TestListTopicFopBranchNodesQueryBuildsTargetSubtrees(t *testing.T) {
	for _, fragment := range []string{
		"FROM content.fop_node_topics AS fnt",
		"WHERE fnt.topic_id = $2",
		"target_codes AS",
		"target_nodes AS",
		"branch_nodes AS",
		"JOIN content.kim_content_elements AS kce",
		"ORDER BY tc.code, tc.fop_document_id, f.order_index, f.id",
		"ORDER BY content_code, fop_document_id, path",
	} {
		if !strings.Contains(listTopicFopBranchNodesQuery, fragment) {
			t.Fatalf("запрос веток ФОП не содержит %q", fragment)
		}
	}
	for _, forbidden := range []string{"coverage_weight", "count("} {
		if strings.Contains(listTopicFopBranchNodesQuery, forbidden) {
			t.Fatalf("запрос веток ФОП не должен содержать %q", forbidden)
		}
	}
}

func TestTaskTopicParentContext(t *testing.T) {
	tests := []struct {
		name                      string
		sectionCode, sectionTitle string
		parentCode, parentTitle   string
		want                      string
	}{
		{name: "раздел и тема", sectionCode: "1", sectionTitle: "Числа", parentCode: "1.2", parentTitle: "Дроби", want: "1 Числа / 1.2 Дроби"},
		{name: "только тема", parentCode: "1.2", parentTitle: "Дроби", want: "1.2 Дроби"},
		{name: "пустой контекст", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := taskTopicParentContext(tt.sectionCode, tt.sectionTitle, tt.parentCode, tt.parentTitle); got != tt.want {
				t.Fatalf("контекст = %q, ожидалось %q", got, tt.want)
			}
		})
	}
}
