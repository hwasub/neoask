package platform

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDetectLocalePrefersTheEnvironment(t *testing.T) {
	windowsKorean := func() string { return "ko-KR" }
	env := MapEnv{"LC_ALL": "ko_KR.UTF-8", "LC_MESSAGES": "ja_JP.UTF-8", "LANG": "en_US.UTF-8"}
	assert.Equal(t, "ko_KR.UTF-8", detectLocale(env, windowsKorean))
	delete(env, "LC_ALL")
	assert.Equal(t, "ja_JP.UTF-8", detectLocale(env, windowsKorean))
	delete(env, "LC_MESSAGES")
	assert.Equal(t, "en_US.UTF-8", detectLocale(env, windowsKorean))
	env["LANG"] = "  "
	assert.Equal(t, "ko-KR", detectLocale(env, windowsKorean))
	assert.Equal(t, "ko-KR", detectLocale(nil, windowsKorean))
}
