package geodata

import "testing"

func TestValidateIPRules(t *testing.T) {
	rules, err := ParseIPRules([]string{"127.0.0.0/8", "::1/128"})
	if err != nil {
		t.Fatalf("ParseIPRules failed: %v", err)
	}
	if err := ValidateIPRules(rules); err != nil {
		t.Fatalf("ValidateIPRules valid rules failed: %v", err)
	}
	for _, bad := range [][]*IPRule{
		{nil},
		{{}},
		{{Value: &IPRule_Custom{}}},
		{{Value: &IPRule_Geoip{}}},
	} {
		if err := ValidateIPRules(bad); err == nil {
			t.Fatalf("expected error for malformed IP rules %+v", bad)
		}
	}
}

func TestValidateDomainRules(t *testing.T) {
	rules, err := ParseDomainRules([]string{"domain:example.com", "regexp:^foo\\.bar$"}, Domain_Substr)
	if err != nil {
		t.Fatalf("ParseDomainRules failed: %v", err)
	}
	if err := ValidateDomainRules(rules); err != nil {
		t.Fatalf("ValidateDomainRules valid rules failed: %v", err)
	}
	badRegex, err := ParseDomainRules([]string{"regexp:[unclosed"}, Domain_Substr)
	if err == nil {
		if err := ValidateDomainRules(badRegex); err == nil {
			t.Fatal("expected error for invalid regex domain rule")
		}
	}
	for _, bad := range [][]*DomainRule{
		{nil},
		{{}},
		{{Value: &DomainRule_Custom{}}},
		{{Value: &DomainRule_Geosite{}}},
	} {
		if err := ValidateDomainRules(bad); err == nil {
			t.Fatalf("expected error for malformed domain rules %+v", bad)
		}
	}
}
