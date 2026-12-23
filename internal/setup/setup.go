// Package setup is the first-run assistant: a few questions in the window, saved to
// playline-data/playline.env (which can be edited by hand later).
package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/ansjdev/playline-tv/internal/config"
)

// Terminal is how the assistant talks to the person.
type Terminal struct {
	In         *bufio.Reader
	Out        io.Writer
	ReadSecret func() (string, error) // input without echo (the key)
}

// Answers are what the assistant collected.
type Answers struct {
	Key        string
	Password   string // empty = generated on the first start and kept in playline.env
	DeviceName string
}

func (t Terminal) line(prompt string) (string, error) {
	fmt.Fprint(t.Out, prompt)
	s, err := t.In.ReadString('\n')
	if err != nil && (s == "" || !errors.Is(err, io.EOF)) {
		return "", err
	}
	return strings.TrimSpace(s), nil
}

// Ask runs the questions. Every answer has a default except the key.
func Ask(t Terminal) (Answers, error) {
	var a Answers
	fmt.Fprint(t.Out, `
  Bem-vindo ao Playline! São 3 perguntas, e dá pra mudar tudo depois no arquivo playline.env.

  1/3  Chave do Spotify Soloist
       Gere a sua em https://developer.spotify.com/dashboard/soloist (precisa de Premium)
       e cole aqui. Ela não aparece enquanto você cola.
`)
	key, err := readKey(t)
	if err != nil {
		return a, err
	}
	a.Key = key

	fmt.Fprint(t.Out, `
  2/3  Senha do admin (a página de ajustes, /admin)
       Só números, de 4 a 8 dígitos, fácil de digitar no controle da TV.
`)
	for {
		p, err := t.line("       Senha (Enter = gerar uma, que fica guardada): ")
		if err != nil {
			return a, err
		}
		if p == "" || config.ValidPassword(p) {
			a.Password = p
			break
		}
		fmt.Fprintln(t.Out, "       Use só números, de 4 a 8 dígitos.")
	}

	fmt.Fprint(t.Out, `
  3/3  Nome do aparelho na lista do Spotify
`)
	for {
		n, err := t.line("       Nome (Enter = Playline): ")
		if err != nil {
			return a, err
		}
		if n == "" {
			n = "Playline"
		}
		if utf8.RuneCountInString(n) <= 40 && !strings.ContainsAny(n, "\"\n") {
			a.DeviceName = n
			break
		}
		fmt.Fprintln(t.Out, "       Use até 40 letras, sem aspas.")
	}
	return a, nil
}

// Values turns the answers into playline.env values.
// AskKey asks only for the Soloist key (the settings file exists but has no key yet).
func AskKey(t Terminal) (string, error) {
	fmt.Fprint(t.Out, `
  Falta a chave do Spotify Soloist.
       Gere a sua em https://developer.spotify.com/dashboard/soloist (precisa de Premium)
       e cole aqui. Ela não aparece enquanto você cola.
`)
	return readKey(t)
}

// readKey reads the key hidden, until it looks like one.
func readKey(t Terminal) (string, error) {
	for {
		fmt.Fprint(t.Out, "       Chave: ")
		k, err := t.ReadSecret()
		fmt.Fprintln(t.Out)
		if err != nil {
			return "", err
		}
		k = strings.TrimSpace(k)
		switch {
		case k == "":
			fmt.Fprintln(t.Out, "       A chave é obrigatória.")
		case strings.ContainsAny(k, " \t\"'"):
			fmt.Fprintln(t.Out, "       Isso não parece uma chave (tem espaço ou aspas). Cole de novo.")
		default:
			return k, nil
		}
	}
}

func (a Answers) Values() map[string]string {
	return map[string]string{"SOLOIST_API_KEY": a.Key, "ADMIN_PASSWORD": a.Password, "DEVICE_NAME": a.DeviceName}
}

// YesNo asks a question whose default is yes.
func YesNo(t Terminal, prompt string) (bool, error) {
	s, err := t.line(prompt + " (S/n): ")
	if err != nil {
		return false, err
	}
	s = strings.ToLower(s)
	return s == "" || s == "s" || s == "sim" || s == "y" || s == "yes", nil
}
