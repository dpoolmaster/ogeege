package content

// RequiredKimAnswerType возвращает тип ответа номера КИМ, совместимый с типом
// ответа задания или видом его проверки: extended требует extended, остальные
// значения (short, choice, пустой) — short.
func RequiredKimAnswerType(answerKind string) AnswerType {
	if answerKind == string(AnswerTypeExtended) {
		return AnswerTypeExtended
	}

	return AnswerTypeShort
}

// AnswerTypeCompatible сообщает, совместим ли тип ответа задания или вид его
// проверки с типом ответа номера КИМ. Пустой тип ответа номера КИМ трактуется
// как short, чтобы сохранить поведение для старых данных.
func AnswerTypeCompatible(answerKind string, kimAnswerType AnswerType) bool {
	if kimAnswerType == "" {
		kimAnswerType = AnswerTypeShort
	}

	return RequiredKimAnswerType(answerKind) == kimAnswerType
}
