[English](README.md) · **Português (Brasil)**

# Testes

| Nível | O quê | Precisa | No CI |
|---|---|---|---|
| 1. Go | fMP4 e `X-Wall`, o relógio (sem pedaços na pausa), LRC, cores da capa, regras do `.env` e da senha, ajustes, trava do login e sessão, rotas recusadas, SSE, sugestões e checagem de iframe, renovação do Soloist (servidor falso), o assistente, comandos de firewall, hash do ffmpeg | nada | Linux e Windows |
| 2. Front | `tsc`, vitest (linha do tempo audível, escolha de cores, linha da letra, layout por modo e posição, teclado da senha), `vite build` com o limite de peso da TV | Node 22 | sim |
| 3. Container | Sobe vazio, senha no log, saúde, PulseAudio dentro, `doctor` | Docker | sim (sem Soloist) |
| 3b. Executável | `playline serve --no-soloist` serve a página, `health`, `doctor` | nada | Linux e Windows |
| 4. Soloist de verdade | Anúncio, tocar/pausar/pular numa TV | `SOLOIST_API_KEY` | não |

## Como rodar

```sh
go vet ./... && go test -race ./...
golangci-lint run
cd web && npm ci && npm run check && npm run build
bash scripts/check-docs.sh
docker build -t playline:dev . && docker run --rm -p 8890:8890 -e PORT=8890 playline:dev playline --no-soloist
```

## Testando na mão

Rode `playline serve --no-soloist` com `PORT=8890` e abra `http://localhost:8890` em 1920×1080.
Use só o teclado (setas, Enter, Esc como Voltar) pra passar pela tela inicial, pelo painel de
ajustes e pelo `/admin`. Cada mudança tem que chegar na aba da TV em menos de um segundo, sem
recarregar.
