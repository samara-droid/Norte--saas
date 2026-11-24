# SAAs — rotina de estudos para o ENEM

Aplicativo local para planejar a semana, registrar sessões de estudo e observar padrões de organização. Não é banco de questões, simulador ou medidor de aprendizagem.

## Começar a usar

O servidor escuta somente em `127.0.0.1`, cria `data.db` ao lado do executável e abre o navegador. Não há contas: este é um perfil local compartilhado por quem usa o mesmo arquivo de dados.

## Makefile

Com Go, Node.js 22+, npm e GNU Make disponíveis (ou dentro de `nix develop`):

```sh
make help
make run            # compila a interface e inicia o app
make check          # testes Go + go vet
make build-windows  # gera saas.exe para Windows amd64
```

Também há `make build` para a plataforma atual, `make build-linux` e `make frontend`. O binário Windows executado não precisa de Node; o Node só é usado ao compilar a interface.

### Binário

Execute `saas.exe` no Windows ou `saas` no Linux/macOS. Para parar o servidor, feche a janela do programa/terminal.

### Desenvolvimento

Com Nix:

```sh
nix develop
cd web && npm install && npm run build
cd .. && go run ./cmd/saas
```

Sem Nix, instale Go 1.25+ e Node 22+, e execute os mesmos comandos. O frontend precisa ser buildado antes do backend, pois os arquivos finais ficam embutidos no binário.

Opções úteis:

```sh
go run ./cmd/saas --no-browser
go run ./cmd/saas --port 8090 --data-dir ./dados
```

## Compilar para Windows

Faça o build do frontend primeiro (`cd web && npm ci && npm run build`) e, na raiz:

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o saas.exe ./cmd/saas
```

O SQLite usa `modernc.org/sqlite` (Go puro, sem CGO). Para Windows ARM64, troque `GOARCH=amd64` por `GOARCH=arm64`.

## O que já está incluído

- Perfil local com objetivo, horas semanais e horários disponíveis por dia.
- Agenda semanal, criação/edição/exclusão e status de blocos.
- Montagem sugerida da semana a partir da disponibilidade, horas e prioridades; preserva blocos existentes e evita sobreposição.
- Registro de sessões com matéria, assunto, tipo, duração e autoavaliação opcional.
- Painel semanal, distribuição por matéria e indicadores simples explicáveis.
- Tema claro/escuro, com preferência salva neste navegador.
- Gêmeo Digital inicial: padrões objetivos de registro, sem alegar domínio do conteúdo.
- Assistente opcional OpenRouter, com modelo configurável, contexto semanal mínimo e limite local de chamadas.
- Exportação JSON e exclusão de dados.

## Dados e privacidade

O arquivo `data.db` contém o perfil e os registros. Guarde uma cópia para backup; exporte pela tela de Configurações. A chave OpenRouter é armazenada localmente no banco SQLite e não é enviada ao frontend. Como o arquivo fica junto do programa, proteja a pasta e o dispositivo; a chave não é criptografada pelo aplicativo. A exportação omite a chave.

O assistente só funciona com internet e envia a pergunta junto de um resumo agregado da semana para a OpenRouter. Não envia observações pessoais nem o histórico completo de mensagens. O uso pode gerar custos de acordo com o modelo e a conta da OpenRouter.

## Fora do MVP

Login/contas, sincronização na nuvem, notificações, mapa de oportunidades educacionais, radar avançado e relatórios compartilháveis. O aplicativo funciona sem configurar IA.
