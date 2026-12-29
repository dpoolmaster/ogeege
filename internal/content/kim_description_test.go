package content

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type kimDescriptionRepo struct {
	validationRepo
	created                *KimNumber
	updated                *KimNumber
	descriptionUpdates     int
	fullUpdates            int
	descriptionUpdatedCopy *KimNumber
}

func (r *kimDescriptionRepo) CreateKimNumber(_ context.Context, _ db.Querier, number *KimNumber) error {
	copied := *number
	r.created = &copied
	r.kim = &copied
	return nil
}

func (r *kimDescriptionRepo) UpdateKimNumber(_ context.Context, _ db.Querier, number *KimNumber) error {
	r.fullUpdates++
	copied := *number
	r.updated = &copied
	r.kim = &copied
	return nil
}

func (r *kimDescriptionRepo) UpdateKimNumberDescription(
	_ context.Context, _ db.Querier, id uuid.UUID, description string, now time.Time,
) error {
	if r.kim == nil || r.kim.ID != id {
		return ErrNotFound
	}
	r.descriptionUpdates++
	r.kim.Description = description
	r.kim.UpdatedAt = now
	copied := *r.kim
	r.descriptionUpdatedCopy = &copied
	return nil
}

func newKimDescriptionFixture() (uuid.UUID, uuid.UUID, *KimNumber, *kimDescriptionRepo) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	kim := &KimNumber{
		ID: kimID, ExamYearID: yearID, Number: 5, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1,
		Title: "Заголовок", Description: "Старое описание",
	}
	repo := &kimDescriptionRepo{validationRepo: validationRepo{
		exam: &Exam{ID: examID, Code: "oge_math"},
		year: &ExamYear{ID: yearID, ExamID: examID},
		kim:  kim,
	}}
	return examID, yearID, kim, repo
}

func TestCreateKimNumberDescriptionValidation(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name        string
		description string
		want        string
		wantErr     bool
	}{
		{name: "обрезает пробелы", description: "  методическое описание  ", want: "методическое описание"},
		{name: "пустое значение", description: "   ", want: ""},
		{name: "граница лимита", description: strings.Repeat("я", 4000), want: strings.Repeat("я", 4000)},
		{name: "превышение лимита", description: strings.Repeat("я", 4001), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &kimDescriptionRepo{validationRepo: validationRepo{
				exam: &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math"},
				year: &ExamYear{ID: yearID, ExamID: uuid.Must(uuid.NewV7())},
			}}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			number, err := service.CreateKimNumber(context.Background(), KimNumberInput{
				ExamYearID: yearID, Number: 1, Part: 1,
				AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, Description: tt.description,
			})
			if tt.wantErr {
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) || validationErr.Field != "description" {
					t.Fatalf("ошибка = %v, ожидалась ValidationError поля description", err)
				}
				if repo.created != nil {
					t.Fatal("номер КИМ не должен создаваться при ошибке валидации")
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if number.Description != tt.want || repo.created == nil || repo.created.Description != tt.want {
				t.Fatalf("описание = %q, сохранено = %+v, ожидалось %q", number.Description, repo.created, tt.want)
			}
		})
	}
}

func TestUpdateKimNumberDescriptionValidation(t *testing.T) {
	tests := []struct {
		name        string
		description string
		want        string
		wantErr     bool
	}{
		{name: "обрезает пробелы", description: "  новое описание  ", want: "новое описание"},
		{name: "пустое значение", description: "   ", want: ""},
		{name: "граница лимита", description: strings.Repeat("я", 4000), want: strings.Repeat("я", 4000)},
		{name: "превышение лимита", description: strings.Repeat("я", 4001), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, yearID, kim, repo := newKimDescriptionFixture()
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			updated, err := service.UpdateKimNumber(context.Background(), kim.ID, KimNumberInput{
				ExamYearID: yearID, Number: kim.Number, Part: kim.Part,
				AnswerType: kim.AnswerType, MaxPrimaryScore: kim.MaxPrimaryScore,
				Title: "Новый заголовок", Description: tt.description,
			})
			if tt.wantErr {
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) || validationErr.Field != "description" {
					t.Fatalf("ошибка = %v, ожидалась ValidationError поля description", err)
				}
				if repo.updated != nil || repo.kim.Title != "Заголовок" || repo.kim.Description != "Старое описание" {
					t.Fatalf("номер КИМ изменён при ошибке валидации: %+v", repo.kim)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if updated.Description != tt.want || repo.updated == nil || repo.updated.Description != tt.want {
				t.Fatalf("описание = %q, сохранено = %+v, ожидалось %q", updated.Description, repo.updated, tt.want)
			}
		})
	}
}

func TestUpdateKimNumberDescriptionPartial(t *testing.T) {
	_, _, kim, repo := newKimDescriptionFixture()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	updated, err := service.UpdateKimNumberDescription(context.Background(), kim.ID, "  Методическое описание  ")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if updated.Description != "Методическое описание" || updated.Title != "Заголовок" ||
		updated.Number != kim.Number || updated.Part != kim.Part ||
		updated.AnswerType != kim.AnswerType || updated.MaxPrimaryScore != kim.MaxPrimaryScore {
		t.Fatalf("обновлённый номер = %+v", updated)
	}
	if repo.fullUpdates != 0 || repo.descriptionUpdates != 1 {
		t.Fatalf("обновлений: полных %d, описания %d", repo.fullUpdates, repo.descriptionUpdates)
	}
	if !updated.UpdatedAt.Equal(repo.descriptionUpdatedCopy.UpdatedAt) {
		t.Fatalf("время обновления = %v, ожидалось %v", updated.UpdatedAt, repo.descriptionUpdatedCopy.UpdatedAt)
	}

	cleared, err := service.UpdateKimNumberDescription(context.Background(), kim.ID, "   ")
	if err != nil {
		t.Fatalf("очистка описания: %v", err)
	}
	if cleared.Description != "" || repo.kim.Description != "" {
		t.Fatalf("описание не очищено: %+v", cleared)
	}

	_, err = service.UpdateKimNumberDescription(context.Background(), uuid.Must(uuid.NewV7()), "текст")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
	}
}
