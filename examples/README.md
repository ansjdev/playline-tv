**English** · [Português (Brasil)](README.pt-BR.md)

# Examples

Each folder has a `docker-compose.yml`; put a `.env` next to it (copy [`.env.example`](../.env.example))
and run `docker compose up -d`.

| Folder | For |
|---|---|
| [linux-host](linux-host) | A Linux server or a VM in bridge mode on your home network |
| [windows-wsl](windows-wsl) | Windows with Docker Engine inside WSL 2 and mirrored networking (`.wslconfig`) |
| [custom-html](custom-html) | Your own page (a big clock here) mounted at `/config/page.html` |

On a Windows or Linux PC the portable executable is simpler than any of these.
