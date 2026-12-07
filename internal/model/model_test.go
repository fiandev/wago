package model

import "testing"

func TestParseJID(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "+62 811-111-111", want: "62811111111@s.whatsapp.net"},
		{in: "628123456789", want: "628123456789@s.whatsapp.net"},
		{in: "628123456789@s.whatsapp.net", want: "628123456789@s.whatsapp.net"},
		{in: "123456789@lid", want: "123456789@lid"},
		{in: "120363000000000001@g.us", want: "120363000000000001@g.us"},
		{in: "", wantErr: true},
		{in: "   ", wantErr: true},
		{in: "abc", wantErr: true},
		{in: "@s.whatsapp.net", wantErr: true},
		{in: "628111@", wantErr: true},
		{in: "6281 11@s.whatsapp.net", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseJID(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseJID(%q) expected error, got %v", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseJID(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got.String() != tc.want {
			t.Errorf("ParseJID(%q) = %q, want %q", tc.in, got.String(), tc.want)
		}
	}
}

func TestIsDirectChat(t *testing.T) {
	if !IsDirectChat("628123456789@s.whatsapp.net") {
		t.Error("expected @s.whatsapp.net to be direct chat")
	}
	if !IsDirectChat("123456789@lid") {
		t.Error("expected @lid to be direct chat")
	}
	for _, non := range []string{"120363000000000001@g.us", "120363000000000001@newsletter", "status@broadcast"} {
		if IsDirectChat(non) {
			t.Errorf("expected %q not to be direct chat", non)
		}
	}
}
