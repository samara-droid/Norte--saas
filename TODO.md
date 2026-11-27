# TODO de implementação — Norte

Documento de handoff para o próximo agente. O objetivo é evoluir o app atual, não recomeçá-lo.

## Direção e limites do produto

- App de organização de estudos para o ENEM com contas individuais; o servidor local permanece restrito a loopback.
- Manter Go, SQLite, Svelte/Vite e o frontend embutido no binário.
- O valor central é transformar planejamento e registros em observações práticas sobre a rotina.
- O Gêmeo Digital descreve organização e adesão; não deve inferir aprendizagem, aprovação ou “melhor horário para aprender”.
- A IA é opcional; todas as funções centrais devem continuar utilizáveis sem ela.
- Cadastro aberto limitado a 50 contas, login e isolamento dos dados por conta fazem parte do escopo atual. Não implementar políticas/LGPD, Radar de organização, Mapa de oportunidades, nuvem ou notificações sem nova decisão.
- Não criar banco de questões, quizzes ou simulados educacionais.

## Já existe — preservar e ampliar

- Perfil local com objetivo, data-alvo, horas por semana, disponibilidade e matérias com prioridades.
- Agenda semanal com CRUD de blocos e estados planejado/concluído/adiado/cancelado.
- Montador de semana que considera disponibilidade, prioridade, duração-alvo e conflitos.
- Registro de sessões com matéria, assunto, horário, duração, tipo, foco/dificuldade opcionais e observações; edição e exclusão.
- Dashboard e métricas semanais básicas; Gêmeo Digital inicial com insights simples e simulação de mover um bloco.
- Assistente OpenRouter opcional, exportação e exclusão dos dados locais, tema claro/escuro e layout responsivo.
- Login/cadastro aberto com limite de contas, senhas com hash, sessões em cookie e banco SQLite separado por conta.
- Marca Norte com bússola, interface/API sem domínio fixo e builds em `out/linux-norte` e `out/windows-norte.exe`.
- Makefile, `flake.nix`, testes Go e build cross-compile para Windows.

Arquivos principais:

- Backend/API/schema: `internal/app/app.go`
- Montador de agenda: `internal/app/planner.go`
- Assistente: `internal/app/ai.go`
- Interface: `web/src/App.svelte` e `web/src/style.css`
- Testes: `internal/app/app_test.go`

## Ordem de implementação

### 1. Planejamento adaptativo com aprovação explícita — prioridade alta

- Alterar o fluxo “Montar semana” para **gerar uma prévia sem gravar blocos**.
- Exibir o que será criado ou movido, horários, matéria e justificativa.
- Oferecer ações explícitas para aceitar, editar ou descartar a prévia.
- Para um bloco adiado, sugerir opções individuais em horários disponíveis; nunca despejar todos os atrasos no dia seguinte.
- Manter criação/edição manual e impedir sobreposições.
- Só persistir mudanças depois da confirmação do usuário.

**Aceite**

- Gerar e descartar uma prévia não altera o banco.
- Aceitar aplica somente as mudanças mostradas; editar permite ajustá-las antes de salvar.
- Blocos existentes e concluídos não são movidos silenciosamente.
- Sugestões respeitam disponibilidade e sinalizam falta de espaço ou conflito.

### 2. Relacionar sessões aos blocos e melhorar métricas

- Permitir iniciar o registro de uma sessão a partir de um bloco, preenchendo matéria, assunto, data e horário.
- Adicionar vínculo opcional entre sessão e bloco; sessões não planejadas continuam permitidas.
- Criar migração SQLite retrocompatível para instalações existentes.
- Evitar contar duas vezes a mesma execução: separar claramente tempo planejado, sessões registradas e blocos marcados como concluídos.
- Calcular planejado versus registrado por matéria e por semana, além dos totais já existentes.
- Manter a origem e o período de cada métrica visíveis na interface.

**Aceite**

- Alterar ou excluir uma sessão vinculada recalcula os indicadores.
- Registros avulsos continuam contribuindo para o tempo registrado, mas não são apresentados como conclusão de um bloco planejado.
- Horas não são descritas como domínio ou aprendizagem.

### 3. Ampliar o Gêmeo Digital com evidências

- Analisar várias semanas, não apenas a semana selecionada, para identificar dias e faixas de horário com mais registros.
- Exigir uma amostra mínima; mostrar quando ainda faltam dados.
- Identificar desvios recorrentes entre planejado e registrado por matéria e adiamentos repetidos.
- Representar cada insight com período, contagens/valores de suporte e explicação verificável.
- Melhorar a simulação de agenda: comparar cenário atual e proposto, considerar disponibilidade, duração e conflitos, sem salvar antes de confirmar.
- Linguagem deve ser descritiva e não culpabilizante.

**Aceite**

- Todo insight pode ser explicado pelos registros usados no cálculo.
- Não usar frases como “você aprende melhor de manhã”.
- Simulação não altera o plano; aplicar a mudança exige confirmação.
- Amostra insuficiente resulta em uma explicação explícita, não em uma conclusão.

### 4. Relatório semanal independente da IA

- Completar a tela/resumo semanal com tempo planejado e registrado, matérias, sessões e estados dos blocos.
- Incluir uma ou duas sugestões simples, determinísticas e justificadas pelos dados.
- Gerar o relatório localmente; não exigir OpenRouter.
- Avaliar exportação/impressão do relatório como melhoria opcional, sem compartilhamento como requisito do MVP.

**Aceite**

- Relatório sempre identifica a semana analisada.
- Sem dados suficientes, informa isso claramente.
- Uma alteração nos registros recalcula o resumo; não persistir cópia desatualizada.

### 5. Tornar o assistente mais útil sem torná-lo obrigatório

- Permitir perguntas sobre o período selecionado, em vez de fixar o contexto à semana corrente do relógio do servidor.
- Enviar apenas os dados necessários à pergunta, incluindo dados por matéria/bloco quando relevantes.
- Instruir o modelo a separar registro, cálculo e recomendação; não inventar fatos e declarar insuficiência de dados.
- Manter recomendações como texto opcional; nenhuma alteração de agenda deve ocorrer sem ação explícita do usuário.
- Conservar um limite simples de chamadas/tokens para controlar uso. Não criar cobrança ou painel por usuário.

**Aceite**

- O assistente usa OpenRouter somente e funciona apenas após configuração voluntária da chave.
- As telas de agenda, registro, métricas, Gêmeo Digital e relatório funcionam sem IA.
- Respostas não afirmam que tempo estudado comprova aprendizagem ou prevê aprovação.

### 6. Verificação e piloto pequeno

- Adicionar testes de unidade para cálculos de adesão, comparações por matéria, amostras insuficientes e simulações.
- Adicionar testes de API para prévia sem persistência, confirmação, migração e atualização de métricas.
- Verificar as telas em celular e desktop; revisar navegação por teclado, rótulos, leitores de tela e contraste.
- Fazer um piloto informal com 1–2 pessoas e corrigir fricções antes de ampliar o escopo.

**Comandos de validação**

```sh
make check
make build
make build-windows
```

O build do frontend usa Node/npm; executar o binário final não requer Node.

## Fora deste plano

- Recuperação de senha, verificação de e-mail e gerenciamento visual de contas.
- Política de privacidade, termos, fluxo LGPD ou tratamento específico de menores.
- Radar de organização e Mapa de oportunidades educacionais.
- Sincronização em nuvem, notificações, funções sociais ou compartilhamento obrigatório.
- Banco de questões, quizzes e simulados de conteúdo.

Não remover utilidades locais já existentes apenas por estarem relacionadas a dados; não expandi-las como requisito deste trabalho.
