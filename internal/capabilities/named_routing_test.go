package capabilities

import (
	"encoding/json"
	"testing"
)

func TestNamedRoutingCapabilityContract(t *testing.T) {
	for _, target := range []string{"darwin", "linux", "windows"} {
		c := declare("dev", target, "arm64", nil).Capabilities
		supported := target != "windows"
		if c.CheckoutIdentity.ReadOnly != true || c.CheckoutIdentity.Normalization != "grove_short_name_dns_v1" || len(c.CheckoutIdentity.SchemaVersions) != 1 || c.CheckoutIdentity.SchemaVersions[0] != 1 || c.CheckoutIdentity.PlatformSupported != supported {
			t.Fatal(c.CheckoutIdentity)
		}
		if c.NamedRouting.ContractVersion != 1 || c.NamedRouting.RegistryVersion != 1 || c.NamedRouting.Activation != "configured_startup" || c.NamedRouting.CollisionScope != "local_user_home_domain_named_clients" || c.NamedRouting.OlderClientsGuarded || c.NamedRouting.PlatformSupported != supported {
			t.Fatal(c.NamedRouting)
		}
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var object map[string]map[string]any
		if err := json.Unmarshal(b, &object); err != nil {
			t.Fatal(err)
		}
		if value, ok := object["named_routing"]["older_clients_guarded"]; !ok || value != false {
			t.Fatal("false guard limitation must be present")
		}
	}
}
