package content

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestTaskAIFillCriteriaFor(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name string
		task Task
		want TaskAIFillCriteria
	}{
		{
			name: "пустое задание",
			task: Task{ID: uuid.Must(uuid.NewV7())},
			want: TaskAIFillCriteria{TopicMissing: true, SolutionMissing: true, AnswerMissing: true},
		},
		{
			name: "назначена крупная тема, а не подтема",
			task: Task{TopicID: &topicID, TopicIsSubtopic: false, ReferenceSolutionMD: "Решение", AnswerDisplay: "1"},
			want: TaskAIFillCriteria{TopicMissing: true},
		},
		{
			name: "заполнены тема, решение и ответ",
			task: Task{TopicID: &topicID, TopicIsSubtopic: true, ReferenceSolutionMD: "Решение", AnswerDisplay: "1"},
		},
		{
			name: "пробелы вместо ответа",
			task: Task{TopicID: &topicID, TopicIsSubtopic: true, ReferenceSolutionMD: "Решение", AnswerDisplay: " \t\n"},
			want: TaskAIFillCriteria{AnswerMissing: true},
		},
		{
			name: "маркер рисунка в решении",
			task: Task{
				TopicID: &topicID, TopicIsSubtopic: true, AnswerDisplay: "1",
				ReferenceSolutionMD: "Решение\n  ```illustration  \r\nkind: geometry\ncaption: Чертёж\nbrief: Описание\n```",
			},
			want: TaskAIFillCriteria{IllustrationsMissing: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TaskAIFillCriteriaFor(tt.task)
			if got != tt.want {
				t.Fatalf("критерии = %+v, ожидалось %+v", got, tt.want)
			}
			if got.Any() != (tt.want != TaskAIFillCriteria{}) {
				t.Fatalf("Any() = %v для %+v", got.Any(), got)
			}
		})
	}
}

func TestTaskAIFillSQLSharesPredicates(t *testing.T) {
	for _, fragment := range []string{
		"status = 'draft'",
		"$5::text IS NULL OR $5::text = 'draft'",
		"$6::uuid IS NULL OR id = $6",
		"ORDER BY id",
		"LIMIT $7",
	} {
		if !strings.Contains(listTaskAIFillCandidatesQuery, fragment) {
			t.Fatalf("запрос кандидатов не содержит %q", fragment)
		}
	}
	if !strings.Contains(taskAIFillStatsQuery, taskAIFillAnyMissingSQL) ||
		!strings.Contains(listTaskAIFillCandidatesQuery, taskAIFillAnyMissingSQL) {
		t.Fatal("статистика и выборка должны использовать общий предикат объединения признаков")
	}
	for _, fragment := range []string{
		"tp.node_type = 'subtopic'",
		"btrim(COALESCE(reference_solution_md, '')) = ''",
		"btrim(COALESCE(answer_display, '')) = ''",
		"```illustration",
	} {
		if !strings.Contains(taskAIFillAnyMissingSQL, fragment) {
			t.Fatalf("общий предикат не содержит %q", fragment)
		}
	}
	if strings.Count(taskAIFillAnyMissingSQL, taskAIFillSolutionMissingSQL) != 1 ||
		!strings.Contains(taskAIFillAnyMissingSQL, " OR "+taskAIFillAnswerMissingSQL) {
		t.Fatal("признаки «все вместе» должны объединяться без двойного счёта")
	}
}
