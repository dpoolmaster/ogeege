// Package docs встраивает документы, которые подставляются в промпты.
package docs

import _ "embed"

// TopicFieldsSpec содержит спецификацию дополнительных полей рубрикатора.
//
//go:embed spec_dop_fields_of_topics.md
var TopicFieldsSpec []byte
