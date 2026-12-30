package migrations

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

func TestLatestVersion(t *testing.T) {
	version, err := LatestVersion()
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if version != 69 {
		t.Fatalf("версия = %d, ожидалась 69", version)
	}
}

func TestImportItemsImageAltMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000069_content_import_items_image_alt.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"UPDATE content.import_items",
		"replace(statement_md, '![]('",
		"'{content_md}'",
		"'{alt}'",
		"'Изображение к заданию'",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000069_content_import_items_image_alt.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "SELECT 1") {
		t.Fatalf("DOWN-миграция должна быть безопасной заглушкой: %s", down)
	}
}

func TestKimNumberDescriptionMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000066_content_kim_number_description.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	if !strings.Contains(string(up), "ADD COLUMN description text") {
		t.Fatalf("UP-миграция не добавляет колонку description: %s", up)
	}
	down, err := fs.ReadFile(FS, "000066_content_kim_number_description.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DROP COLUMN IF EXISTS description") {
		t.Fatalf("DOWN-миграция не удаляет колонку description: %s", down)
	}
}

func TestDetermineTaskKimDescriptionsMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000068_ai_determine_task_kim_descriptions.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"'determine_task_kim'", "{{kim_descriptions}}", "Описания номеров КИМ-кандидатов",
		"учитывая описания", "'archived'", "'active'", "'01900000-0000-7000-8000-000000000028'",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция выбора КИМ не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000068_ai_determine_task_kim_descriptions.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.prompt_templates") ||
		!strings.Contains(string(down), "'01900000-0000-7000-8000-000000000028'") ||
		!strings.Contains(string(down), "SET status = 'active'") {
		t.Fatalf("DOWN-миграция не восстанавливает прежнюю версию шаблона: %s", down)
	}
}

func TestKimDescriptionTemplatesMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000067_ai_kim_description_templates.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"'determine_task_topic'", "'determine_task_topic_branch'", "'determine_task_topic_subtopic'",
		"'generate_task_solution'", "{{kim_description}}", "'archived'", "'active'",
		"'01900000-0000-7000-8000-000000000024'", "'01900000-0000-7000-8000-000000000025'",
		"'01900000-0000-7000-8000-000000000026'", "'01900000-0000-7000-8000-000000000027'",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция шаблонов не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000067_ai_kim_description_templates.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.prompt_templates") ||
		!strings.Contains(string(down), "'01900000-0000-7000-8000-000000000027'") ||
		!strings.Contains(string(down), "SET status = 'active'") {
		t.Fatalf("DOWN-миграция не восстанавливает прежние версии шаблонов: %s", down)
	}
}

func TestTaskAIFillMarksMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000065_content_task_ai_fill_marks.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"CREATE TABLE content.task_ai_fill_marks",
		"task_id               uuid PRIMARY KEY REFERENCES content.tasks (id) ON DELETE CASCADE",
		"error_step            text NOT NULL DEFAULT ''",
		"error_message         text NOT NULL DEFAULT ''",
		"failed_at             timestamptz",
		"kim_changed_at        timestamptz",
		"previous_kim_number   integer",
		"updated_at            timestamptz NOT NULL",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000065_content_task_ai_fill_marks.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DROP TABLE IF EXISTS content.task_ai_fill_marks") {
		t.Fatalf("DOWN-миграция не удаляет таблицу: %s", down)
	}
}

func TestTaskChangesMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000064_content_task_changes.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"CREATE TABLE content.task_changes",
		"task_id    uuid NOT NULL REFERENCES content.tasks (id) ON DELETE CASCADE",
		"actor_id   uuid NOT NULL",
		"actor_role text NOT NULL",
		"changes    jsonb NOT NULL",
		"ON content.task_changes (task_id, created_at DESC, id DESC)",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000064_content_task_changes.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DROP TABLE IF EXISTS content.task_changes") {
		t.Fatalf("DOWN-миграция не удаляет таблицу: %s", down)
	}
}

func TestAIModelSupportsImagesMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000060_ai_model_supports_images.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{"ai.models", "supports_images", "boolean NOT NULL DEFAULT false"} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция не содержит %q: %s", fragment, up)
		}
	}
	down, err := fs.ReadFile(FS, "000060_ai_model_supports_images.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DROP COLUMN supports_images") {
		t.Fatalf("DOWN-миграция не удаляет колонку: %s", down)
	}
}

func TestGenerateTaskSolutionAnswerTemplateMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000062_ai_generate_task_solution_answer_template.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"'generate_task_solution'", "'archived'", "'active'", "'01900000-0000-7000-8000-000000000023'",
		"{{attached_images}}", "{{answer_display}}", "answer — краткий итоговый ответ",
		"solution — полное эталонное решение", `"answer"`, `"solution"`,
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция шаблона с ответом не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000062_ai_generate_task_solution_answer_template.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.prompt_templates") ||
		!strings.Contains(string(down), "'01900000-0000-7000-8000-000000000023'") {
		t.Fatalf("DOWN-миграция не удаляет версию шаблона: %s", down)
	}
}

func TestGenerateTaskSolutionImagesTemplateMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000061_ai_generate_task_solution_images_template.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"'generate_task_solution'", "'archived'", "'active'", "version", "{{attached_images}}",
		"изображения-рисунки", "'01900000-0000-7000-8000-000000000022'",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция шаблона с изображениями не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000061_ai_generate_task_solution_images_template.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.prompt_templates") ||
		!strings.Contains(string(down), "'01900000-0000-7000-8000-000000000022'") {
		t.Fatalf("DOWN-миграция не удаляет версию шаблона: %s", down)
	}
}

func TestGenerateTaskSolutionTemplateMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000059_ai_generate_task_solution_template.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"'generate_task_solution'", "'active'", "{{track}}", "{{subject}}", "{{exam_year}}",
		"{{grade}}", "{{topic_path}}", "{{kim_number}}", "{{kim_title}}", "{{kim_part}}",
		"{{kim_answer_type}}", "{{difficulty}}", "{{statement}}", "{{options}}",
		"{{answer_display}}", "{{answer_rules}}", "```illustration", "MetaPost",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция шаблона решения не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000059_ai_generate_task_solution_template.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.prompt_templates") ||
		!strings.Contains(string(down), "'01900000-0000-7000-8000-000000000021'") {
		t.Fatalf("DOWN-миграция не удаляет версию шаблона: %s", down)
	}
}

func TestGenerateTaskSolutionMigrationRoute(t *testing.T) {
	up, err := fs.ReadFile(FS, "000058_ai_generate_task_solution.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	if !strings.Contains(string(up), "'generate_task_solution'") || !strings.Contains(string(up), "'standard'") {
		t.Fatalf("UP-миграция не добавляет маршрут generate_task_solution: %s", up)
	}
	down, err := fs.ReadFile(FS, "000058_ai_generate_task_solution.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.operation_routes") ||
		!strings.Contains(string(down), "'generate_task_solution'") {
		t.Fatalf("DOWN-миграция не удаляет маршрут: %s", down)
	}
}

func TestDetermineTaskKimBranchesMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000057_ai_determine_task_kim_branches.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"determine_task_kim", "fop_code", "{{branches}}", "{{candidate_kims}}",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция шаблона выбора КИМ не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000057_ai_determine_task_kim_branches.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.prompt_templates") {
		t.Fatalf("DOWN-миграция не удаляет версию шаблона: %s", down)
	}
}

func TestDetermineTaskKimMigrationRoute(t *testing.T) {
	up, err := fs.ReadFile(FS, "000056_ai_determine_task_kim.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	if !strings.Contains(string(up), "'determine_task_kim'") || !strings.Contains(string(up), "'standard'") {
		t.Fatalf("UP-миграция не добавляет маршрут determine_task_kim: %s", up)
	}
	down, err := fs.ReadFile(FS, "000056_ai_determine_task_kim.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.operation_routes") ||
		!strings.Contains(string(down), "'determine_task_kim'") {
		t.Fatalf("DOWN-миграция не удаляет маршрут: %s", down)
	}
}

func TestDetermineTaskTopicSectionsMigration(t *testing.T) {
	up, err := fs.ReadFile(FS, "000055_ai_determine_task_topic_sections.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, fragment := range []string{
		"determine_task_topic_branch", "determine_task_topic_subtopic",
		"Каталог разделов рубрикатора", "{{section_code}}", "{{section_title}}",
	} {
		if !strings.Contains(string(up), fragment) {
			t.Fatalf("UP-миграция шаблонов не содержит %q", fragment)
		}
	}
	down, err := fs.ReadFile(FS, "000055_ai_determine_task_topic_sections.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.prompt_templates") {
		t.Fatalf("DOWN-миграция не удаляет версии шаблонов: %s", down)
	}
}

func TestDetermineTaskTopicFormMigrationRoutes(t *testing.T) {
	up, err := fs.ReadFile(FS, "000054_ai_determine_task_topic_form.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	for _, operation := range []string{"determine_task_topic_branch", "determine_task_topic_subtopic"} {
		if !strings.Contains(string(up), "'"+operation+"'") {
			t.Fatalf("UP-миграция не добавляет операцию %s: %s", operation, up)
		}
	}
	if !strings.Contains(string(up), "'standard'") {
		t.Fatalf("UP-миграция не добавляет роль standard: %s", up)
	}
	down, err := fs.ReadFile(FS, "000054_ai_determine_task_topic_form.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.operation_routes") ||
		!strings.Contains(string(down), "'determine_task_topic_branch'") ||
		!strings.Contains(string(down), "'determine_task_topic_subtopic'") {
		t.Fatalf("DOWN-миграция не удаляет маршруты: %s", down)
	}
}

// TestNoCrossSchemaReferences проверяет, что новые миграции не создают
// Foreign Key на чужую схему. Межсхемная целостность обеспечивается сервисом.
func TestDetermineTaskTopicMigrationRoutes(t *testing.T) {
	up, err := fs.ReadFile(FS, "000053_ai_determine_task_topic.up.sql")
	if err != nil {
		t.Fatalf("прочитать UP-миграцию: %v", err)
	}
	if !strings.Contains(string(up), "'determine_task_topic'") || !strings.Contains(string(up), "'standard'") {
		t.Fatalf("UP-миграция не добавляет маршрут standard: %s", up)
	}
	down, err := fs.ReadFile(FS, "000053_ai_determine_task_topic.down.sql")
	if err != nil {
		t.Fatalf("прочитать DOWN-миграцию: %v", err)
	}
	if !strings.Contains(string(down), "DELETE FROM ai.operation_routes") ||
		!strings.Contains(string(down), "'determine_task_topic'") {
		t.Fatalf("DOWN-миграция не удаляет маршрут: %s", down)
	}
}

func TestNoCrossSchemaReferences(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		allowed map[string]bool
	}{
		{name: "progress", file: "000033_progress.up.sql", allowed: map[string]bool{"progress": true}},
		{name: "parent", file: "000034_parent.up.sql", allowed: map[string]bool{"parent": true}},
		{name: "templates", file: "000035_notify_report_templates.up.sql", allowed: map[string]bool{"notify": true, "ai": true}},
		{name: "billing", file: "000036_billing.up.sql", allowed: map[string]bool{"billing": true}},
		{name: "billing-lock", file: "000037_learning_billing_lock.up.sql", allowed: map[string]bool{"learning": true}},
		{name: "payment-template", file: "000038_notify_payment_template.up.sql", allowed: map[string]bool{"notify": true}},
		{name: "notify-inapp", file: "000039_notify_inapp.up.sql", allowed: map[string]bool{"notify": true}},
		{name: "notify-channels", file: "000040_notify_templates_channels.up.sql", allowed: map[string]bool{"notify": true}},
		{name: "profile-reminders", file: "000041_profile_session_reminders.up.sql", allowed: map[string]bool{"profile": true}},
		{name: "tools", file: "000042_tools.up.sql", allowed: map[string]bool{"tools": true}},
		{name: "free-plan-practice-limit", file: "000043_free_plan_practice_limit.up.sql", allowed: map[string]bool{"billing": true}},
		{name: "theory-prompt-generation", file: "000044_theory_prompt_generation.up.sql", allowed: map[string]bool{"content": true}},
		{name: "tools-drawing-kind", file: "000045_tools_drawing_kind.up.sql", allowed: map[string]bool{"tools": true}},
		{name: "fop-reference", file: "000046_fop_reference.up.sql", allowed: map[string]bool{"content": true}},
		{name: "tools-manual-drawing-source", file: "000047_tools_manual_drawing_source.up.sql", allowed: map[string]bool{"tools": true}},
		{name: "kim-fop-content-links", file: "000048_kim_fop_content_links.up.sql", allowed: map[string]bool{"content": true}},
		{name: "tools-drawing-scene", file: "000049_tools_drawing_scene.up.sql", allowed: map[string]bool{"tools": true}},
		{name: "fop-node-topics", file: "000050_fop_node_topics.up.sql", allowed: map[string]bool{"content": true}},
		{name: "fop-node-topics-topic-code", file: "000051_fop_node_topics_topic_code.up.sql", allowed: map[string]bool{"content": true}},
		{name: "ai-model-routing", file: "000052_ai_model_routing.up.sql", allowed: map[string]bool{"ai": true}},
		{name: "ai-determine-task-topic", file: "000053_ai_determine_task_topic.up.sql", allowed: map[string]bool{"ai": true}},
		{name: "ai-generate-task-solution", file: "000058_ai_generate_task_solution.up.sql", allowed: map[string]bool{"ai": true}},
		{name: "ai-generate-task-solution-template", file: "000059_ai_generate_task_solution_template.up.sql", allowed: map[string]bool{"ai": true}},
		{name: "ai-model-supports-images", file: "000060_ai_model_supports_images.up.sql", allowed: map[string]bool{"ai": true}},
		{name: "ai-generate-task-solution-images-template", file: "000061_ai_generate_task_solution_images_template.up.sql", allowed: map[string]bool{"ai": true}},
		{name: "content-task-changes", file: "000064_content_task_changes.up.sql", allowed: map[string]bool{"content": true}},
		{name: "content-kim-number-description", file: "000066_content_kim_number_description.up.sql", allowed: map[string]bool{"content": true}},
		{name: "ai-kim-description-templates", file: "000067_ai_kim_description_templates.up.sql", allowed: map[string]bool{"ai": true}},
		{name: "ai-determine-task-kim-descriptions", file: "000068_ai_determine_task_kim_descriptions.up.sql", allowed: map[string]bool{"ai": true}},
	}

	referencePattern := regexp.MustCompile(`(?i)REFERENCES\s+([a-z_]+)\.[a-z_]+`)

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content, err := fs.ReadFile(FS, test.file)
			if err != nil {
				t.Fatalf("прочитать миграцию: %v", err)
			}

			for _, match := range referencePattern.FindAllStringSubmatch(string(content), -1) {
				schema := strings.ToLower(match[1])
				if !test.allowed[schema] {
					t.Errorf("%s: ссылка на чужую схему %q в %q", test.file, schema, match[0])
				}
			}
		})
	}
}
