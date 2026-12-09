package presets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, text string) ([]Preset, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "presets")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func TestLoad(t *testing.T) {
	list, err := load(t, `
# фронт и API вместе
preset tsunami
    domain local.tsunami.nebius.dev
    ports  443 4443
    ttl    4h

preset pair
    ports 8080:80   # локальный 8080 → 80 на той стороне
    host  dev
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("ждал 2 шаблона, получил %d", len(list))
	}
	ts := list[0]
	if ts.Name != "tsunami" || ts.TTL != 4*time.Hour || len(ts.Ports) != 2 || ts.Ports[1] != (Port{4443, 4443}) {
		t.Fatalf("tsunami разобран не так: %+v", ts)
	}
	if !ts.Matches("local.tsunami.nebius.dev", 443) || ts.Matches("localhost", 443) || ts.Matches("local.tsunami.nebius.dev", 80) {
		t.Fatal("tsunami совпадает не там")
	}
	if ts.TTLWord() != "на 4 ч" {
		t.Fatalf("TTLWord: %q", ts.TTLWord())
	}
	pair := list[1]
	if pair.Host != "dev" || pair.TTL != 0 || pair.Ports[0] != (Port{8080, 80}) || pair.Ports[0].String() != "8080→80" {
		t.Fatalf("pair разобран не так: %+v", pair)
	}
	if !pair.Matches("anything", 8080) {
		t.Fatal("шаблон без domain должен подходить к любому адресу")
	}
}

func TestLoadMissing(t *testing.T) {
	list, err := Load(filepath.Join(t.TempDir(), "нет"))
	if err != nil || list != nil {
		t.Fatalf("отсутствующий файл — не ошибка: %v %v", list, err)
	}
}

func TestLoadErrors(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"ports 1", "до первого preset"},
		{"preset a\n", "не указаны ports"},
		{"preset a\nports 70000", "некорректный порт"},
		{"preset a\nports 1 1", "дважды"},
		{"preset a\nports 1\nttl soon", "не понял ttl"},
		{"preset a\nports 1\nwhat 1", "неизвестная директива"},
		{"preset a\nports 1\npreset a\nports 2", "уже был"},
	} {
		_, err := load(t, tc.text)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: ждал ошибку про %q, получил %v", tc.text, tc.want, err)
		}
	}
}
