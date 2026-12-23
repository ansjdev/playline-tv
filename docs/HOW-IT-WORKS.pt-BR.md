[English](HOW-IT-WORKS.md) · **Português (Brasil)**

# Como o Playline funciona

## O fluxo

```mermaid
flowchart TB
  phone["<b>Celular</b><br/>App do Spotify"] --> cloud["<b>Nuvem do Spotify</b><br/>Conta e músicas"]
  cloud --> soloist["<b>Soloist</b><br/>Player sem tela no PC"]
  soloist --> capture["<b>Captura</b><br/>Só o som do Soloist"]
  capture --> clock["<b>Relógio + ffmpeg</b><br/>Pedaços AAC de 1 s"]
  clock --> server["<b>Servidor Playline</b><br/>/live, /api"]
  lrclib["<b>LRCLIB</b><br/>Letra sincronizada"] --> server
  server --> tv["<b>Página da TV</b><br/>Som, barra, letra"]

  classDef fora fill:#444444,stroke:#878787,color:#EFEFEF
  classDef pc fill:#0F6E56,stroke:#5DCAA5,color:#E1F5EE
  classDef tela fill:#3C3489,stroke:#AFA9EC,color:#EEEDFE
  class phone,cloud,lrclib fora
  class soloist,capture,clock,server pc
  class tv tela
```

1. Alguém escolhe **Playline** no Spotify. O **Soloist** (o aparelho Connect oficial do Spotify,
   sem tela) recebe a sessão e toca.
2. O som vai pra uma saída virtual, então nada sai nas caixas do computador:
   - **Windows:** um helper pequeno em Rust (`capture.exe`, embutido no `playline.exe`) grava só o
     processo do Soloist com o loopback por processo do WASAPI.
   - **Linux e Docker:** uma saída nula do PulseAudio/PipeWire chamada `playline`, gravada com o
     `parec`.
3. O **relógio** entrega o som em passos de 10 ms e preenche buracos com silêncio, pra TV nunca
   ficar sem. Com a música pausada ele não manda nada e a fila esvazia.
4. O **ffmpeg** transforma em pedaços fMP4 numerados de 1 segundo (AAC). Cada pedaço leva o
   `X-Wall`, a hora do servidor em que o Soloist tocou a primeira amostra, e o `X-Wall-Marks` onde
   ela pula.
5. A **TV** pede os pedaços um por um (`/live/seg?n=`) e fica 6 s atrás do ao vivo. Um pedido que
   falha pede o mesmo pedaço de novo, então nada se perde; depois de uma queda maior que 12 s ela
   volta pro ao vivo. TVs sem Media Source Extensions recebem o `/stream.mp3`.
6. O **estado** (faixa, posição, pausa, volume) vem do WebSocket local do Soloist e chega na TV por
   Server-Sent Events. A TV converte o que está tocando de volta pro `X-Wall`, então a barra de
   progresso, a letra e as cores acompanham o som que você ouve, não o servidor.
   A **próxima música** vem da fila do Soloist: o Playline pede ela (`get_queue`) quando um
   celular conecta e quando a faixa troca, e o Soloist também manda `queue_changed` sozinho. Como
   a TV toca alguns segundos atrás, logo depois de uma troca ela mostra como "a seguir" a música
   atual do Soloist, até o som alcançar.

## Servidor e TV

| Servidor (Go) | Página da TV (TypeScript, ~9 KB gzip) |
|---|---|
| Roda e renova o Soloist, captura, corta o som | Toca os pedaços com 6 s de reserva |
| Busca a letra no LRCLIB, guarda as últimas 40 | Pede a letra uma vez por música |
| Escolhe 3 cores escuras de cada capa | Faz o fade com `@property` do CSS |
| Desenha os QR codes da Jam em SVG | Mostra uma imagem |
| Confere se um site aceita iframe, sugestões do Google | Tela inicial, painel de ajustes (carregado quando abre) |
| Ajustes no `settings.json`, mandados por SSE | Aplica como classes no body, sem recarregar |
| **Esticar o site**: serve o site na `STRETCH_PORT`, põe o `stretch.js` nas páginas dele | Abre o site por essa porta |

O fundo são três camadas pequenas de gradiente ampliadas e movidas só com `transform`, na GPU; ele
congela com `animation-play-state` sempre que a música não está tocando. A página atualiza 4 vezes
por segundo e só mexe no DOM no que mudou. Uma vez por minuto ela conta os quadros por um segundo;
abaixo de 20 fps duas vezes seguidas, o fundo para de vez.

O `stretch.js` procura, nos dois primeiros níveis do body do site, o maior elemento posto com
`position: absolute/fixed` e um `scale()` igual nos dois eixos que ocupa a largura ou a altura da
janela: o palco de tamanho fixo. Ele guarda esse tamanho como base (ex.: 1920×1080), deixa o palco
tão largo ou tão alto quanto o formato da área pede (nunca menor que a base), escala por igual e
centraliza. Roda depois do tratamento de resize da própria página e de novo sempre que a página
mexe no palco, e manda um `resize` pra página redistribuir o conteúdo no espaço novo.

## Play, pause e a reserva

Play e pause pelo celular são na hora: o estado chega por SSE e a TV chama `audio.pause()` na
hora, guardando a reserva. Ao voltar ela toca a reserva na hora e o som novo emenda depois, sem
buraco. Pular, voltar e trocar de faixa são ouvidos depois dos 6 s da reserva, como a barra.

## A Jam e o Desconectar

Quem está conectado cria a Jam no próprio Spotify. Pra mostrar o QR code na TV, escaneia o "Criou
uma Jam? Mostre ela aqui" da barra (abre o `/jam`) e cola o link do convite; o Soloist também avisa
a Jam sozinho quando consegue. **Desconectar** (na barra, no `/admin` ou depois do tempo parado)
pausa, para o Soloist, apaga a sessão e limpa a Jam, pra próxima pessoa conectar.

## Processos e recuperação

| Processo | O que faz | Como volta |
|---|---|---|
| `playline` (janela) | Vigia o servidor | Reabre com espera crescente (1 a 30 s) |
| `playline serve` | HTTP, SSE, relógio, pedaços, repetidor mDNS | A janela reabre; no Docker, `restart: unless-stopped` |
| Soloist | Aparelho Spotify Connect | Reaberto com espera; renovado pelo link do Spotify 3 dias antes de vencer |
| Captura (`capture.exe` / `parec`) | Grava o som | Reaberta junto com o Soloist |
| ffmpeg | Corta os pedaços / MP3 | Reaberto sozinho |
| Vigia | 15 s "tocando" sem som ou sem pedaço | Reinicia a cadeia; depois de 3 vezes, encerra o servidor pra começar do zero |

No Windows um Job Object, e no Linux o aviso de morte do pai, fazem todo processo filho acabar
junto com o Playline, mesmo numa queda. A página da TV reconecta a SSE sozinha e recarrega quando a
versão do servidor muda.

## Como mexer

- Servidor: `go test ./...`; rode com `go run ./cmd/playline serve --no-soloist` (página e
  silêncio, sem Spotify) e `PORT=8890`.
- Front: `cd web && npm run dev` repassa a API pro servidor na 8890 (`PLAYLINE_DEV_BACKEND` pra
  trocar). `npm run build` confere o limite de peso da TV.
- Mantenha a TV leve: nada de `requestAnimationFrame` (fora a medição de fps), nenhum timer abaixo
  de 250 ms, anime só `transform` e `opacity`.
