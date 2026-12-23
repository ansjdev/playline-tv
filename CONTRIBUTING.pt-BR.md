[English](CONTRIBUTING.md) · **Português (Brasil)**

# Contribuindo

Valeu por ajudar! O Playline tem duas regras que vêm antes de tudo:

1. **A TV é fraca.** A página da TV tem que continuar leve: 25 KB de JS e 8 KB de CSS (gzip),
   nada de `requestAnimationFrame` fora da medição de fps, nenhum timer abaixo de 250 ms, anime só
   `transform` e `opacity`. O `npm run build` falha quando passa do limite.
2. **Tudo funciona com o controle.** Só setas, OK e Voltar. Letra grande, foco visível.

## Preparar

```sh
git clone https://github.com/ansjdev/playline-tv && cd playline-tv
cd web && npm ci && npm run build && cd ..
go run ./cmd/playline serve --no-soloist     # página e silêncio na PORT (8080), sem Spotify
```

Com uma chave do Soloist em `playline-data/playline.env` dá pra rodar de verdade com
`go run ./cmd/playline`. Pro front com recarga automática: `cd web && npm run dev` (ele repassa a
API pra `http://localhost:8890`).

No Windows o helper de captura tem que estar junto do código Go antes de compilar o
`playline.exe`: `cargo build --release --manifest-path capture/Cargo.toml` e copie o `capture.exe`
pra `internal/audio/winhelper/` (o CI faz isso).

## Antes de um pull request

- `go vet ./...`, `golangci-lint run`, `go test ./...`
- `cd web && npm run check && npm run build`
- `bash scripts/check-docs.sh`
- `CHANGELOG.md` em **Unreleased**, docs nas **duas** línguas.
- Nunca faça commit de chaves, senhas, arquivos `.env` nem links pessoais.

## Estilo

- Go: biblioteca padrão primeiro, pacotes pequenos, erros em português quando o usuário vê.
- TypeScript: sem framework, nenhuma dependência em tempo de execução na página da TV.
- Texto pro usuário (TV, `/admin`, terminal) em português do Brasil; código, comentários e
  mensagens de commit em inglês. As docs são espelhadas em inglês e português.
