package content

import (
	"context"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// Тестовые репозитории не работают с реальной блокировкой строк:
// метод нужен только чтобы удовлетворить интерфейс Repository.

func (r *deleteBlockersRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *deleteTopicRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *demoRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *imageReferencesRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *importTestRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *kesRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *subtopicsRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *taskStatusRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *taskMismatchRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *validationRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *variantDeleteRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *variantStatusRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *fakeVariantRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *cloneTestRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}
