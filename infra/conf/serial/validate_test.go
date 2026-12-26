package serial_test

import (
	"strings"
	"testing"

	"github.com/xtls/xray-core/infra/conf/serial"
)

func TestValidateJSONConfigKCPWithoutCoreImport(t *testing.T) {
	raw := `{"outbounds":[{"protocol":"freedom","streamSettings":{"network":"kcp","kcpSettings":{}}}]}`
	if err := serial.ValidateJSONConfig(strings.NewReader(raw)); err != nil {
		t.Fatalf("ValidateJSONConfig with kcp failed without core import: %v", err)
	}
}
