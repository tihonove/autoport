// Package presets — шаблоны: наборы портов, которые пробрасываются вместе.
//
// Некоторым страницам одного порта мало: фронт на 443 ходит в API на 4443, и
// пробрасывать их по очереди, по одному заходу на каждый, — лишняя возня.
// Шаблон описывает такой набор целиком, а страница выбора предлагает его
// одной кнопкой. Хост по-прежнему выбирается в момент обращения, если
// шаблон его не закрепил.
//
// Формат — как у ~/.ssh/config, по директиве на строку:
//
//	preset tsunami
//	    domain local.tsunami.nebius.dev
//	    ports  443 4443
//	    ttl    4h
//
// Файл перечитывается на каждый запрос, как и ssh-конфиг: поправил — и сразу
// видно, без перезапуска сервиса.
package presets

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Port — пара «локальный → на той стороне». В файле пишется как 443 или 8443:443.
type Port struct {
	Local  int
	Remote int
}

func (p Port) String() string {
	if p.Local == p.Remote {
		return strconv.Itoa(p.Local)
	}
	return fmt.Sprintf("%d→%d", p.Local, p.Remote)
}

type Preset struct {
	Name    string
	Domains []string // пусто — подходит к любому адресу с нужным портом
	Ports   []Port
	TTL     time.Duration // 0 — навсегда
	Host    string        // пусто — какой выберут в форме
}

// Matches — предлагать ли шаблон на странице выбора для этого адреса.
// Порт, в который упёрлись, обязан входить в набор: иначе кнопка поднимет
// что-то, но не то, что нужно открывшейся странице.
func (p Preset) Matches(domain string, port int) bool {
	if !slices.ContainsFunc(p.Ports, func(pp Port) bool { return pp.Local == port }) {
		return false
	}
	return len(p.Domains) == 0 || slices.Contains(p.Domains, domain)
}

// TTLWord — срок жизни для кнопки: «на 4 ч», «навсегда».
func (p Preset) TTLWord() string {
	if p.TTL == 0 {
		return "навсегда"
	}
	if p.TTL%time.Hour == 0 {
		return fmt.Sprintf("на %d ч", int(p.TTL.Hours()))
	}
	if p.TTL%time.Minute == 0 {
		return fmt.Sprintf("на %d мин", int(p.TTL.Minutes()))
	}
	return "на " + p.TTL.String()
}

// DefaultPath — файл в XDG-каталоге конфигов. В dotfiles он ложится
// симлинком, как любой другой конфиг.
func DefaultPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "autoport", "presets")
}

// Load читает файл. Файла нет — это не ошибка, просто шаблонов нет.
func Load(path string) ([]Preset, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var (
		out []Preset
		cur *Preset
		n   int
	)
	finish := func() error {
		if cur == nil {
			return nil
		}
		if len(cur.Ports) == 0 {
			return fmt.Errorf("шаблон %s: не указаны ports", cur.Name)
		}
		out = append(out, *cur)
		return nil
	}

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		n++
		line, _, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		key, args := strings.ToLower(fields[0]), fields[1:]
		bad := func(format string, a ...any) error {
			return fmt.Errorf("%s:%d: %s", path, n, fmt.Sprintf(format, a...))
		}

		if key == "preset" {
			if err := finish(); err != nil {
				return nil, bad("%v", err)
			}
			if len(args) != 1 {
				return nil, bad("нужно ровно одно имя: preset <имя>")
			}
			if slices.ContainsFunc(out, func(p Preset) bool { return p.Name == args[0] }) {
				return nil, bad("шаблон %s уже был выше", args[0])
			}
			cur = &Preset{Name: args[0]}
			continue
		}
		if cur == nil {
			return nil, bad("%s до первого preset", key)
		}

		switch key {
		case "domain":
			if len(args) == 0 {
				return nil, bad("domain без значения")
			}
			for _, d := range args {
				cur.Domains = append(cur.Domains, strings.ToLower(d))
			}
		case "ports":
			if len(args) == 0 {
				return nil, bad("ports без значения")
			}
			for _, a := range args {
				p, err := parsePort(a)
				if err != nil {
					return nil, bad("%v", err)
				}
				if slices.ContainsFunc(cur.Ports, func(x Port) bool { return x.Local == p.Local }) {
					return nil, bad("локальный порт %d указан дважды", p.Local)
				}
				cur.Ports = append(cur.Ports, p)
			}
		case "ttl":
			if len(args) != 1 {
				return nil, bad("ttl — одно значение: 5m, 4h или forever")
			}
			if args[0] == "forever" || args[0] == "0" {
				cur.TTL = 0
				continue
			}
			d, err := time.ParseDuration(args[0])
			if err != nil || d <= 0 {
				return nil, bad("не понял ttl %q: нужно вроде 5m, 4h или forever", args[0])
			}
			cur.TTL = d
		case "host":
			if len(args) != 1 {
				return nil, bad("host — одно имя из ~/.ssh/config")
			}
			cur.Host = args[0]
		default:
			return nil, bad("неизвестная директива %s", key)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if err := finish(); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return out, nil
}

// Find — шаблон по имени.
func Find(list []Preset, name string) (Preset, bool) {
	i := slices.IndexFunc(list, func(p Preset) bool { return p.Name == name })
	if i < 0 {
		return Preset{}, false
	}
	return list[i], true
}

func parsePort(s string) (Port, error) {
	l, r, pair := strings.Cut(s, ":")
	local, err := strconv.Atoi(l)
	if err != nil || local < 1 || local > 65535 {
		return Port{}, fmt.Errorf("некорректный порт %q", s)
	}
	remote := local
	if pair {
		remote, err = strconv.Atoi(r)
		if err != nil || remote < 1 || remote > 65535 {
			return Port{}, fmt.Errorf("некорректный порт %q", s)
		}
	}
	return Port{Local: local, Remote: remote}, nil
}
