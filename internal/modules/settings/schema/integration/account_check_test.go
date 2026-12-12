package settingsintegration

import (
	"testing"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestDefaultAccountCheckRequiresPurchase(t *testing.T) {
	if !DefaultAccountCheckConfig().RequirePurchase {
		t.Fatalf("require_purchase must default to true")
	}
}

func TestDecodeAccountCheckKeepsExplicitFalse(t *testing.T) {
	config := DecodeAccountCheckConfig(jsonmap.JSON{
		constants.SettingFieldAccountCheckRequirePurchase: false,
	}, DefaultAccountCheckConfig())

	if config.RequirePurchase {
		t.Fatalf("explicit false must be preserved")
	}
}

func TestDecodeAccountCheckFallsBackToTrueWhenFieldMissing(t *testing.T) {
	config := DecodeAccountCheckConfig(jsonmap.JSON{
		constants.SettingFieldAccountCheckEnabled: true,
	}, DefaultAccountCheckConfig())

	if !config.RequirePurchase {
		t.Fatalf("missing field must fall back to the default (true)")
	}
}

func TestEncodeAccountCheckRoundTrip(t *testing.T) {
	raw := EncodeAccountCheckConfig(AccountCheckConfig{
		Enabled:         true,
		Endpoint:        "https://upstream.example/check",
		RequirePurchase: false,
		TimeoutSeconds:  15,
		CacheTTLSeconds: 60,
	})

	if value, ok := raw[constants.SettingFieldAccountCheckRequirePurchase].(bool); !ok || value {
		t.Fatalf("require_purchase must be encoded as false, got %#v", raw[constants.SettingFieldAccountCheckRequirePurchase])
	}

	decoded := DecodeAccountCheckConfig(raw, DefaultAccountCheckConfig())
	if decoded.RequirePurchase {
		t.Fatalf("round trip must preserve require_purchase=false")
	}
	if decoded.Endpoint != "https://upstream.example/check" {
		t.Fatalf("round trip changed endpoint to %q", decoded.Endpoint)
	}
}
