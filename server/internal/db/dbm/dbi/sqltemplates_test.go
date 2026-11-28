package dbi

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSQLTemplatesMissingKeyPanics(t *testing.T) {
	templates := NewSQLTemplates(`---------------------------------------
--TEST_KEY 测试模板
SELECT 1`)
	assert.Equal(t, "SELECT 1", templates.Get("TEST_KEY"))
	assert.Panics(t, func() { templates.Get("MISSING_KEY") }, "模板缺键必须 fail-fast，禁止返回空串继续执行")
}
