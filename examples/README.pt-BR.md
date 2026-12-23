[English](README.md) · **Português (Brasil)**

# Exemplos

Cada pasta tem um `docker-compose.yml`; ponha um `.env` do lado (copie o [`.env.example`](../.env.example))
e rode `docker compose up -d`.

| Pasta | Pra quê |
|---|---|
| [linux-host](linux-host) | Um servidor Linux ou uma VM em modo bridge na rede de casa |
| [windows-wsl](windows-wsl) | Windows com o Docker Engine dentro do WSL 2 e rede espelhada (`.wslconfig`) |
| [custom-html](custom-html) | Sua própria página (aqui um relógio grande) montada em `/config/page.html` |

Num PC com Windows ou Linux o executável portátil é mais simples que qualquer um destes.
