package commands

import (
	"reflect"
	"testing"
)

func TestCapabilitiesArguments(t *testing.T) {
	for _, tt := range []struct {
		args, want []string
		selected   bool
	}{
		{[]string{"capabilities", "--json"}, []string{"capabilities", "--json"}, true},
		{[]string{"--check-update", "capabilities", "--json"}, []string{"capabilities", "--check-update", "--json"}, true},
		{[]string{"--bad", "capabilities"}, []string{"capabilities", "--bad"}, true},
		{[]string{"--help", "capabilities"}, []string{"capabilities", "--help"}, true},
		{[]string{"help", "capabilities"}, []string{"capabilities", "--help"}, true},
		{[]string{"help", "logs", "capabilities"}, nil, false},
		{[]string{"logs", "capabilities"}, nil, false},
		{[]string{"up", "--service", "capabilities"}, nil, false},
		{[]string{"--bad", "value", "capabilities"}, nil, false},
		{[]string{"--", "capabilities"}, nil, false},
		{nil, nil, false},
	} {
		got, selected := capabilitiesArguments(tt.args)
		if selected != tt.selected || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("%v => %v %v", tt.args, got, selected)
		}
	}
}
