# Norte — rotina de estudos

O Norte ajuda a planejar a semana, registrar sessões e observar padrões de organização dos estudos. Não é banco de questões, simulador ou medidor de aprendizagem.

## Executar localmente

Com Go 1.25+, Node.js 22+, npm e GNU Make (ou dentro de `nix develop`):

```sh
make run       # compila a interface e inicia o app
make check     # testes Go + go vet
make help
```

O servidor escuta em `127.0.0.1` e abre o navegador. A interface e a API usam caminhos relativos, sem domínio fixo. Por segurança contra DNS rebinding, no modo normal só aceita hosts locais. Atrás de um proxy reverso local, habilite `NORTE_TRUST_LOCAL_PROXY=true` para aceitar o domínio que o proxy encaminha; o servidor continua sem liberar conexões diretas pela rede.

## Contas

O cadastro é aberto até o limite global de **50 contas**. Ao atingir o limite, contas existentes continuam podendo entrar, mas novos cadastros são recusados. O valor padrão pode ser alterado com `NORTE_MAX_ACCOUNTS` (de 1 a 1.000.000).

Para provisionar uma conta de demonstração, configure as variáveis de ambiente antes do primeiro início:

```sh
export NORTE_DEMO_USERNAME="demo"
export NORTE_DEMO_PASSWORD="defina-uma-senha-com-6-caracteres-ou-mais"
make run
```

Não há credenciais padrão embutidas. A conta de demonstração só é criada quando ambas as variáveis são fornecidas e conta no limite de contas. Use uma senha exclusiva e não a inclua em commits, documentação pública ou logs. O cadastro usa nome de usuário e senha; não há envio nem verificação de e-mail.

## Binários

Os builds vão para `out/`:

```sh
make build          # plataforma atual, por exemplo out/linux-norte
make build-linux    # out/linux-norte (amd64)
make build-linux-arm64 # out/linux-norte-arm64 (ARM64)
make build-windows  # out/windows-norte.exe (amd64)
```

Para Windows ARM64, use `make build-windows GOARCH=arm64`. Os executáveis incluem o frontend e não precisam de Node.js para rodar. Dados são armazenados junto ao diretório de dados do app; use `--data-dir` para escolher outro local.

## Desenvolvimento

```sh
nix develop
cd web && npm ci && npm run build
cd .. && go run ./cmd/saas --no-browser
```

Também é possível usar `go run ./cmd/saas --port 8090 --data-dir ./dados`. O frontend precisa ser compilado antes do backend porque seus arquivos são embutidos no executável.

## Recursos

- Conta com login, logout e cadastro aberto limitado a 50 contas por padrão.
- Banco SQLite separado por conta, além do banco de contas e sessões.
- Perfil, disponibilidade, matérias, agenda semanal e registro de sessões.
- Prévia de planejamento que só grava após confirmação.
- Métricas semanais, relatório local e Gêmeo Digital com evidências e simulação sem salvar.
- Assistente OpenRouter opcional, exportação JSON e exclusão dos dados da conta.
- Tema claro/escuro e layout responsivo.

## Dados e segurança

O banco de contas fica em `data.db`; os bancos individuais ficam em `data.db.users/`. Senhas são armazenadas com PBKDF2, sessões usam tokens aleatórios em cookies `HttpOnly` e os dados de cada conta ficam em arquivos SQLite separados. O banco e a pasta de usuários recebem permissões locais restritas. Faça backups da pasta inteira.

Atrás de um proxy HTTPS, configure `NORTE_TRUST_LOCAL_PROXY=true` e `NORTE_COOKIE_SECURE=true` para aceitar o host encaminhado e marcar o cookie de sessão como `Secure`. O app continua escutando apenas em loopback; o proxy deve conectar-se localmente. O nome do domínio não é fixado no código.

A chave OpenRouter é armazenada sem criptografia no banco individual da conta e nunca retornada pelo bootstrap ou exportação. A exportação informa apenas se há uma chave configurada. Proteja os arquivos de dados e os backups. O assistente envia à OpenRouter a pergunta e um resumo do período selecionado; o uso pode gerar custos conforme o modelo.

## Ainda não incluído

Hospedagem, domínio, recuperação de senha, verificação de e-mail, gerenciamento de contas, sincronização em nuvem e vídeo de demonstração. Para publicar, será necessário configurar HTTPS/proxy, variáveis de ambiente e uma conta de teste sem compartilhar segredos no repositório.
