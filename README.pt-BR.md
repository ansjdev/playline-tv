[English](README.md) · **Português (Brasil)**

# Playline TV

[![CI](https://github.com/ansjdev/playline-tv/actions/workflows/ci.yml/badge.svg)](https://github.com/ansjdev/playline-tv/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/ansjdev/playline-tv)](https://github.com/ansjdev/playline-tv/releases)
[![Licença: MIT](https://img.shields.io/badge/licen%C3%A7a-MIT-green)](LICENSE)
[![Imagem](https://img.shields.io/badge/ghcr.io-playline--tv-blue)](https://github.com/ansjdev/playline-tv/pkgs/container/playline-tv)

Qualquer página em tela cheia na TV, com uma barra de player do Spotify embaixo. Quem está no Wi-Fi
escolhe **Playline** na lista de aparelhos do Spotify e a música toca na TV, com capa, progresso,
letra sincronizada e o QR code da sua Jam.

Feito pra TVs que não rodam dois apps ao mesmo tempo: a página e a música saem de uma aba só do
navegador.

![Player embaixo, sobre um mapa de vento](docs/images/player-bottom.jpg)

| Player em cima | Player na direita |
|---|---|
| ![Player em cima](docs/images/player-top.jpg) | ![Player na direita](docs/images/player-right.jpg) |
| **Player na esquerda** | **Uma linha** |
| ![Player na esquerda](docs/images/player-left.jpg) | ![Uma linha embaixo](docs/images/one-line-bottom.jpg) |
| **Uma linha do lado (trilho)** | |
| ![Uma linha do lado](docs/images/one-line-side.jpg) | |

Sites nas imagens: Windy, Wikipedia, NASA Eyes e Kaspersky Cybermap. A música foi simulada pras
imagens e as linhas de letra são ilustrativas. As capas dos álbuns pertencem aos seus donos.

## Início rápido

| Windows (PC) | Linux (PC) | Docker (servidor) |
|---|---|---|
| Baixe `playline-windows-amd64.zip` em [Releases](https://github.com/ansjdev/playline-tv/releases), descompacte, dê dois cliques no `playline.exe` e responda as 3 perguntas | Baixe `playline-linux-<arch>.tar.gz`, descompacte, rode `./playline` e responda as 3 perguntas | `cp .env.example .env`, preencha `SOLOIST_API_KEY` e rode `docker compose up -d` |

Depois abra o endereço que ele mostra (`http://<este computador>:8080`) no navegador da TV, aperte
**Começar** e escolha um site na tela inicial. Os ajustes ficam em `/admin`, pelo controle.

As 3 perguntas: a chave do Soloist ([gere aqui](https://developer.spotify.com/dashboard/soloist),
digitada escondida), uma senha numérica do admin (Enter = o Playline gera uma e guarda) e o nome do
aparelho (Enter = "Playline"). Aí ele baixa o Soloist e o ffmpeg das fontes oficiais e oferece as
regras do firewall.

```sh
# Docker, a partir de um clone deste repositório
cp .env.example .env
docker compose up -d
docker compose logs playline   # mostra o endereço e, no primeiro início, a senha do admin
```

## Firewall

| O quê | Protocolo / porta | Por quê |
|---|---|---|
| Página da TV | TCP `PORT` (8080) | A TV abre o player e baixa o som |
| Site esticado | TCP `STRETCH_PORT` (`PORT`+1, 8081) | Só com **Esticar o site** ligado: a TV abre o site pelo Playline |
| Descoberta do Spotify Connect | UDP 5353 (mDNS) | O celular acha o aparelho na lista |
| Conexão do Spotify Connect | TCP, uma porta que o Soloist escolhe a cada início | O celular entrega a sessão pro aparelho. Windows: uma regra pro `soloist.exe`; Linux: TCP só da rede de casa |
| API do Soloist | TCP `WS_PORT` | **Não libera**: só escuta em `127.0.0.1` |

Só a rede **Privada / local**, nunca a Pública, nada pra internet.

- **Windows:** `playline firewall add` mostra as regras e pede permissão de administrador uma vez
  (regras por programa pro `playline.exe` e o `soloist.exe`, perfil Privado). `playline firewall
  remove` tira tudo. Se o Wi-Fi estiver como **Pública**, o Windows bloqueia a TV e o celular:
  Configurações → Rede e Internet → Wi-Fi → Perfil de rede: **Privada**. O `playline doctor` avisa,
  e também conta as regras que o próprio Windows cria quando você clica em "Permitir" no aviso dele.
- **Linux:** com `ufw` ou `firewalld` ligado, o assistente mostra os comandos e roda com `sudo` só
  se você disser sim.
- **Docker:** vale o firewall do servidor, mesmas portas.
- **VPN ligada:** o anúncio pode sair pela VPN e o celular não vê o aparelho. O Playline repete o
  anúncio na rede de casa (`MDNS_RELAY`); o `playline doctor` diz se é o seu caso.

```sh
# ufw
sudo ufw allow proto tcp to any port 8080,8081 comment "Playline TV"
sudo ufw allow proto udp to any port 5353 comment "Playline TV mDNS"
sudo ufw allow from 192.168.1.0/24 to any port 1024:65535 proto tcp comment "Playline TV Connect"   # a sua rede de casa
# firewalld
sudo firewall-cmd --permanent --add-port=8080/tcp --add-port=8081/tcp
sudo firewall-cmd --permanent --add-service=mdns
sudo firewall-cmd --permanent --add-rich-rule='rule family="ipv4" source address="192.168.1.0/24" port port="1024-65535" protocol="tcp" accept'
sudo firewall-cmd --reload
```

## Portátil

Nada é instalado. Na primeira vez o Playline cria `playline-data/` ao lado do executável com tudo
o que usa: `playline.env`, `settings.json`, o Soloist e a sessão dele, o ffmpeg (no Windows), o
helper de captura (Windows) e `logs/`. Fechar a janela encerra tudo o que ele abriu, mesmo se o
processo for morto. Apagar a pasta remove tudo.

- **Atualizar:** troque o executável; a `playline-data/` fica.
- **SmartScreen do Windows:** o executável não é assinado, então o Windows avisa na primeira vez:
  **Mais informações → Executar assim mesmo**. Confira o arquivo com o `SHA256SUMS` da Release.

## Configuração

**`.env` (ou `playline-data/playline.env`)**: só o que precisa reiniciar.

| Variável | O que é |
|---|---|
| `SOLOIST_API_KEY` | Chave do Soloist (obrigatória). Nunca sai do servidor |
| `ADMIN_PASSWORD` | Senha do `/admin`, só números, de 4 a 8. Vazia = o Playline gera uma de 6 dígitos no primeiro início, mostra e guarda em `playline-data/playline.env` (Docker: no volume `/data`). Apague ela lá pra gerar outra |
| `DEVICE_NAME` | Nome na lista de aparelhos do Spotify (padrão `Playline`) |
| `PORT` · `WS_PORT` | Porta da página (8080) · API local do Soloist, nunca aberta pra rede (9123) |
| `STRETCH_PORT` | Porta do site esticado (**Esticar o site** no `/admin`). Vazio = `PORT`+1 |
| `BITRATE` | Qualidade do som mandado pra TV, kbit/s (192) |
| `LAN_IP` · `MDNS_RELAY` | IP da rede de casa (vazio = automático) · repetir o anúncio (`auto`, `on`, `off`) |
| `AUDIO_DEVICE` | Só Windows: `auto` (procura uma saída virtual pro PC ficar mudo), `padrao` ou o nome da saída |
| `ALLOWED_HOSTS` | Nomes extras pelos quais o Playline pode ser aberto, separados por vírgula (ex.: o domínio de um proxy reverso). IP, `localhost`, nomes simples e `.local`/`.lan`/`.home.arpa`/`.internal` sempre funcionam |

**`/admin`**: tudo da tela, vale na hora, sem recarregar a TV nem parar a música. Controle: ↑↓
escolhem a linha, ←→ mudam, OK confirma, Voltar fecha. Na própria TV, aperte uma seta no player e
escolha **Ajustes**: o mesmo painel abre por cima do player.

| Ajuste | Valores (padrão) |
|---|---|
| Página | Site salvo / HTML do container (se montado) / **Trocar site** volta pra tela inicial |
| Página interativa | Sim / **Não** (como o "interagir" do OBS: Não = só exibição) |
| Esticar o site | Sim / **Não**: um site desenhado num tamanho fixo (um painel de 1920×1080 que se escala pra caber) ocupa a área toda em vez de deixar faixas vazias. Área mais larga ganha largura, mais alta (barra do lado, TV em pé) ganha altura; nada distorce |
| Posição do player | **Embaixo** / Em cima / Esquerda / Direita (esquerda e direita viram coluna) |
| Modo do player | **Completo** / Uma linha / Sem barra (só o som). Uma linha na esquerda ou direita vira um trilho fino, da largura da capa, com a música em pé |
| Tamanho | Mínimo = o player completo, passos de 0,5 rem; igual em 1080p e 4K |
| Letra · Jam | **Ligada** / Desligada |
| A seguir | **Ligado** / Desligado: a próxima música da fila, no lugar da letra da direita (embaixo da letra na coluna do lado, no fim da barra em Uma linha, no pé do trilho) |
| Liberar o aparelho parado | 15 / **30** / 60 min / nunca |

## HTML personalizado e segurança

Monte sua página na criação e escolha **Página → HTML do container** no `/admin`:

```yaml
    volumes:
      - ./page.html:/config/page.html:ro
```

Ela roda num iframe com `sandbox="allow-scripts"` e sem `allow-same-origin`, servida com uma CSP
própria: tem origem opaca e não alcança o player, os cookies, o armazenamento nem a API. O site
salvo roda num iframe com sandbox e `referrerpolicy="no-referrer"`; sem interação, também fica
`inert`. Toda rota que muda algo exige JSON, o cabeçalho `X-Playline` e a mesma origem, e as do
admin também exigem o cookie de sessão (`HttpOnly`, `SameSite=Strict`). O Playline só responde
quando aberto por IP ou por um nome local (mais o `ALLOWED_HOSTS`), então um site não consegue
apontar o domínio dele pro seu PC pra chegar na API (DNS rebinding), e a checagem de site nunca
busca endereços do próprio PC. Sites que proíbem aparecer
dentro de outra página (`X-Frame-Options`, `frame-ancestors`) não podem ser exibidos; o Playline
confere isso antes de salvar.

**Esticar o site** serve o site salvo pelo Playline na `STRETCH_PORT` e põe nas páginas dele um
script pequeno que acha o palco de tamanho fixo e muda o formato dele. Essa porta é outra origem,
diferente da do player: o site continua sem alcançar o player, o armazenamento e a API, e o cookie
de sessão do Playline é tirado de tudo que vai pra ele. As regras do próprio site continuam valendo
(um que recusa iframe continua recusado), endereços do próprio PC nunca são buscados, e sites que
já acompanham a janela ficam como estão.

## Por que Soloist e captura de som

O Spotify não tem API de player web pra navegador de TV. O **Spotify Soloist** é o aparelho
Connect oficial do Spotify, sem tela: o Playline roda ele, captura só o som dele, corta em pedaços
de 1 segundo com o ffmpeg e a TV toca com 6 segundos de reserva, então quedas curtas de rede nunca
são ouvidas. A letra vem do [LRCLIB](https://lrclib.net) e acompanha o som que sai de verdade da TV.

Os pontos fracos, sem rodeios:

- Chaves e builds do Soloist vencem a cada 90 dias. O Playline renova a build sozinho pelo link
  oficial do Spotify, alguns dias antes, e avisa no `/admin` se não conseguir.
- O Spotify não permite redistribuir o Soloist, então ele é baixado na primeira vez e nunca vai
  nas Releases nem na imagem.
- O Docker Desktop (Windows/macOS) não consegue anunciar aparelhos na rede de casa: use o
  executável nesses casos, ou o WSL com rede espelhada ([exemplo](examples/windows-wsl)).

> [!WARNING]
> É preciso Spotify Premium pra tocar em aparelhos Spotify Connect como o Playline. Ele é só pra
> rede local: não exponha na internet. Testado numa TV Samsung (Tizen 9); outros navegadores de TV
> com Media Source Extensions devem funcionar, e há um modo MP3 pros demais.

## Rotas

| Rota | O quê |
|---|---|
| `/` | Página da TV |
| `/admin` | Ajustes (senha) |
| `/jam` | Colar o link da Jam pelo celular |
| `/page` | O HTML do container (com sandbox) |
| `/live/info` · `/live/init` · `/live/seg` | Som em pedaços fMP4 de 1 s com a hora do servidor de cada um (`X-Wall`) |
| `/stream.mp3` | MP3 contínuo, plano B |
| `/api/events` | Estado, ajustes e reprodução ao vivo (Server-Sent Events) |
| `/api/state` · `/api/lyrics` · `/api/jam.svg` | Retrato · letra sincronizada · QR da Jam |
| `/api/health` | Saúde do servidor (também `playline health`) |

## Atualizar e remover

- **Executável:** troque pra atualizar; apague a pasta pra remover. No Windows rode
  `playline firewall remove` antes, se tiver criado as regras.
- **Docker:** `docker compose pull && docker compose up -d` pra atualizar;
  `docker compose down -v` remove o container e os dados.

## Problemas

O `playline doctor` (ou `docker compose exec playline playline doctor`) confere a configuração, o
Soloist, o ffmpeg, o som, a rede, VPNs, o firewall e o servidor, e mostra o comando exato pra
corrigir cada problema. Nunca mostra a chave nem a senha. Uma versão curta roda a cada início; os
avisos aparecem no log e no `/admin`.

```text
playline-data/logs/playline.log      tudo o que o Playline fez (gira a cada 5 MB)
playline-data/soloist.log            a saída do próprio Soloist
[tv 192.168.1.50] som: tocando em pedaços   a TV conta o que o player dela está fazendo
```

## Organização do projeto

```text
cmd/playline/        o executável: assistente, serve, doctor, firewall, health
internal/            pacotes Go: audio (captura, relógio, fMP4, MP3), soloist, httpapi, settings,
                     auth, lyrics, palette, mdns, doctor, setup, fetch, platform, supervisor
web/                 a página da TV, /admin e /jam (Vite + TypeScript, sem framework), embutidos
capture/             helper de captura do Windows (Rust, WASAPI por processo), compilado no CI
docker/ Dockerfile   a imagem (ffmpeg + PulseAudio)
examples/            compose pra Linux, Windows com WSL e uma página HTML própria
docs/                como funciona
```

## Testes

Testes de unidade em Go, testes do front (vitest), um limite de peso pra página da TV (25 KB de JS
e 8 KB de CSS, gzip) e testes de fumaça do executável e do container rodam no CI em Linux e
Windows. Veja [tests/README.pt-BR.md](tests/README.pt-BR.md).

## Roadmap

- macOS (precisa de um jeito de capturar só o som do Soloist).
- Executável do Windows assinado.
- Mais modelos de TV testados.

## Legal

Sem afiliação com o Spotify. Spotify, Spotify Connect e Soloist são marcas da Spotify AB. O Soloist
e o ffmpeg são baixados das fontes oficiais e não são redistribuídos aqui. A página exibida na TV é
do dono dela.

## Licença

[MIT](LICENSE)
