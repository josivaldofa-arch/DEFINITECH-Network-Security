# Auditoria de segurança — Action Broker Windows

Data da auditoria: 2026-12-28  
Branch: `definitech/windows-native`  
Base: ARTEX, fork DEFINITECH

## Objetivo

Registrar o estado real da autorização de ações antes da implementação do Action Broker. Este documento não altera o comportamento do executável.

## Achados confirmados

### 1. Os agentes usam modo de permissões que ignora solicitações de aprovação

Os seguintes pontos configuram `permission.ModeBypass`:

- `agent/mainagent.go`
- `agent/planner.go`
- `agent/worker.go`
- `agent/goals.go`

No SDK norma, `permission.Evaluate` trata `ModeBypass` como atalho para `Allowed()`, depois de verificar somente regras de bloqueio e uma decisão `Deny` explícita do próprio tool. Portanto, decisões `AskUser` emitidas por ferramentas não geram aprovação humana nesses agentes.

### 2. A camada Guard não constitui, sozinha, uma autorização obrigatória

Em `guard/guard.go`:

- `preToolUse` registra inicialmente a chamada como `allow`.
- Se o interceptor for nil, a chamada segue sem bloqueio.
- Se a ferramenta não estiver habilitada na configuração de interceptação, a chamada segue sem bloqueio.
- Se nenhuma regra corresponder e o juiz de fallback não produzir decisão, a chamada segue sem bloqueio.

Esse comportamento foi desenhado para a camada de interceptação configurável, mas não atende ao requisito DEFINITECH de autorização obrigatória para remediação.

### 3. MCP stdio já usa o executor gerenciado no modo local

`server/mcpstdio.go` inicia processos locais por `toolguard.StartManagedProcess`. Em Windows, `internal/toolguard/cgroup_windows.go` cria o Job Object, inicia o processo suspenso, atribui-o ao Job Object e só então retoma a thread primária. Falhas de criação/atribuição impedem a execução.

As ferramentas MCP expostas retornam `permission.AskUser`; entretanto, o modo `ModeBypass` dos agentes neutraliza essa solicitação na etapa de avaliação do SDK.

### 4. Executor Windows já implementa isolamento básico de processos

Arquivos relevantes:

- `internal/toolguard/cgroup_windows.go`: Job Objects, limite de memória, limite de processos e encerramento da árvore.
- `internal/toolguard/process.go`: ciclo de vida de processos gerenciados.
- `internal/toolguard/runner.go`: timeout, captura limitada de saída e encerramento.
- `internal/toolguard/runner_windows_test.go`: testes Windows de descendentes, memória e encerramento.

Os testes Windows ainda precisam ser executados em runner Windows real; leitura estática do código não equivale a validação de runtime.

## Requisitos obrigatórios do Action Broker

1. Ser uma camada central de política, independente de regras opcionais de interceptação.
2. Distinguir consulta/observação, alteração de configuração, contenção e remediação.
3. Exigir aprovação humana explícita para ações de remediação e operações destrutivas.
4. Não aceitar `ModeBypass`, regras de permissão persistentes ou timeout como autorização para remediação.
5. Vincular a aprovação à ação exata, parâmetros, alvo, escopo e validade; alterações nos parâmetros invalidam a aprovação.
6. Registrar solicitação, decisão, identidade/contexto, execução, resultado e verificação posterior.
7. Em falha do broker, da auditoria ou do mecanismo de aprovação, bloquear a remediação (fail-closed).
8. Encaminhar processos filhos, inclusive MCP stdio, pelo executor gerenciado; manter shell interativo desabilitado na primeira versão.
9. Não desligar serviços críticos, alterar acesso remoto nem reiniciar servidores sem autorização específica.

## Próximas etapas

1. Mapear todos os pontos de criação de sessão e execução de ferramentas dos agentes.
2. Definir a classificação de ações e o contrato de autorização tipado do broker.
3. Integrar o broker ao ponto comum de execução, antes de qualquer efeito colateral, sem depender de `guard/intercept` opcional.
4. Criar testes para aprovação exata, replay, alteração de parâmetros, expiração, cancelamento, indisponibilidade e auditoria.
5. Executar a suíte e os testes de integração em `windows-2022`.
6. Só então habilitar as ações remediadoras na interface e no serviço Windows.

## Limites desta auditoria

Esta auditoria foi feita por inspeção estática dos arquivos da branch. Não declara que o pacote já esteja pronto para produção, que os testes Windows tenham passado ou que o Action Broker já esteja implementado.


## Complemento técnico — ponto comum de execução no SDK

A inspeção do SDK github.com/Autumn-27/norma v0.4.3 confirmou o fluxo em harness/tools.go, função execOne:

1. valida o schema;
2. executa permission.Evaluate (onde ModeBypass pode autorizar a chamada);
3. executa o hook PreToolUse, se Options.Hooks estiver configurado;
4. chama CoreTool.Call;
5. executa PostToolUse, se configurado.

Isso define uma fronteira mais segura para o broker: um hook obrigatório de pré-execução, instalado em todas as sessões, pode bloquear a chamada depois da avaliação permissiva do SDK e antes de CoreTool.Call. A camada não deve depender de IsToolEnabled, regras configuráveis ou do resultado de permission.Evaluate.

Um wrapper somente em CoreTool.Call não é suficiente como solução geral: o SDK também injeta ferramentas próprias na criação da sessão (por exemplo, WebFetch, web_search, Todo e ferramentas de tarefas em segundo plano). Essas ferramentas não necessariamente passam pelo conjunto recebido em AugmentTools. O hook do SDK alcança tanto ferramentas fornecidas pelo host quanto ferramentas adicionadas pelo próprio SDK.

### Requisitos de integração derivados

- O hook do broker deve ser obrigatório e fail-closed; ausência de configuração ou erro interno não pode equivaler a autorização.
- O hook deve executar a política de segurança antes de qualquer chamada de ferramenta e registrar a decisão; o hook opcional atual do Guard não deve ser tratado como broker.
- A aprovação humana deve ser criada pelo mecanismo de aprovação do host, mas com parâmetros fixos de segurança: timeout sempre resulta em negação, sem permitir a configuração de timeout como autorização.
- A aprovação precisa ser vinculada ao hash canônico da chamada (nome da ferramenta, argumentos completos, alvo e contexto da tarefa/sessão). A chamada efetivamente executada deve corresponder exatamente ao que foi aprovado.
- O SDK também precisa ser considerado em sessões de chat, planner, worker, main agent, ferramentas de decomposição de objetivos e fluxos de captura/settlement. Não basta instalar o hook somente no chat.
- A classificação não pode depender apenas de IsReadOnly nem de expressões regulares de comandos: ferramentas de domínio podem alterar dados internos sem constituir remediação de host; operações MCP e comandos de shell exigem classificação contextual.

### Estado após o complemento

A fronteira técnica de execução do SDK foi identificada. Ainda é necessário localizar e unificar todos os pontos de construção de agentcore.Options/sessões e conectar o broker ao contexto real de aprovação/auditoria. Nenhuma ação remediadora foi liberada por este complemento, e o código executável permanece sem alteração.


## Implementação inicial do broker obrigatório — 2026-12-28

A branch agora contém uma primeira implementação executável da fronteira obrigatória. Ela ainda não equivale à conclusão de toda a arquitetura de Action Broker descrita acima.

### Cobertura das sessões

- `agent.newAgentSession(ctx, opts)` sempre instala uma cadeia de hooks obrigatória.
- Se o contexto não fornecer o hook de segurança, a sessão usa um hook fail-closed que bloqueia qualquer ferramenta.
- Os hooks são vinculados aos fluxos de chat, main agent, planner, worker e decomposição de objetivos.
- O contexto de tarefa/conversa é propagado para o mecanismo de aprovação, permitindo associar a solicitação à tarefa ou conversa correspondente.

### Política de ferramentas aplicada

- Ferramentas confinadas ao workspace, ferramentas de leitura do SDK e ferramentas internas de domínio são tratadas como ferramentas da aplicação.
- Toda chamada a `Bash`, ferramenta MCP (`mcp__*`) ou ferramenta desconhecida exige uma aprovação humana individual.
- Expansão explícita de escopo por `add_task_scope` ou `add_company_scope` exige aprovação.
- `insert_assets` exige aprovação quando inclui `root_domain`, pois esse tipo adiciona todo o domínio raiz ao escopo. Descobertas de host exato (`subdomain`, `ip`, `service`, `endpoint`) permanecem autônomas.
- `set_constraints` exige aprovação quando adiciona uma restrição `allow`, que pode relaxar os limites de operação. Restrições `deny` continuam autônomas.
- `add_intent` valida os ativos contra o escopo da tarefa antes de criar a intenção.
- `shell_open` e `shell_send` são bloqueadas sem possibilidade de aprovação, mantendo o shell interativo fora do escopo da primeira versão.
- Regras automáticas de allow, `ModeBypass`, configuração de ferramentas opcionais e decisões do juiz LLM não substituem a aprovação obrigatória.
- O timeout da aprovação é fixado em 300 segundos e sempre resulta em negação. Falha do broker, cancelamento ou ausência de interceptor também bloqueiam a chamada.

Essa política é intencionalmente conservadora: até existir classificação contextual confiável, todos os comandos Bash exigem aprovação, inclusive comandos que poderiam ser somente leitura. Ferramentas MCP e ferramentas não reconhecidas também exigem aprovação, mesmo quando possam ser somente leitura.

### Vínculo e auditoria da aprovação

Cada solicitação obrigatória cria um registro pendente individual e aguarda a decisão associada àquele registro. O fluxo de captura associa o nome da ferramenta e o hash da entrada bruta ao identificador de chamada do SDK (`ToolUseID`), além do contexto de tarefa/conversa. Não há cache de autorização nem regra persistente de allow criada pela aprovação.

A integração utiliza o registro de auditoria e o mecanismo de aprovação já existentes em `intercept.HandleAsk`. Hooks auxiliares podem transformar argumentos antes da verificação; o pipeline aplica os defaults escalares do schema antes do broker obrigatório, que roda por último e avalia os argumentos efetivos que serão entregues a `CoreTool.Call`. O contexto preserva a entrada original do SDK para correlacionar `ToolUseID`, enquanto `InputDigest` usa o JSON canônico dos argumentos efetivos. Como o SDK executa ferramentas adiadas internamente por `ExecuteExtraTool` sem um segundo hook, o pipeline também normaliza os `params` aninhados com o schema da ferramenta real antes da aprovação; `ExecuteExtraTool` permanece sempre sujeito à aprovação humana. Panics em hooks também bloqueiam a chamada. O teste de integração verifica aprovação, recusa, execução ou bloqueio do efeito e a presença de `Correlation`, `ToolUseID` e `InputDigest`.

### Testes adicionados e validação pendente

- Testes unitários para bloqueio fail-closed de ferramentas externas/desconhecidas.
- Testes para bloqueio incondicional do shell interativo.
- Teste da política que força timeout deny, mesmo quando uma regra anterior especifica timeout allow.
- Testes para o fallback fail-closed, composição de hooks e bloqueio em caso de panic.
- Testes para defaults de schema antes da aprovação, correlação do input original com o digest efetivo e parâmetros de ferramentas adiadas.
- Testes para nomes de ferramentas duplicados/reservados, expansão de escopo, inserção de domínio raiz e relaxamento de restrições `allow`.
- Teste de integração do fluxo SDK sob `permission.ModeBypass`, com aprovação e recusa humanas.

O workflow Windows foi ampliado para formatar os arquivos alterados e executar `go test ./guard ./agent`. A execução em `windows-2022` está pendente; portanto, não se declara ainda compilação ou testes aprovados.

### Lacunas restantes antes de considerar o broker concluído

1. Executar e corrigir a suíte Windows real.
2. Adicionar testes explícitos de replay, alteração de parâmetros, expiração, cancelamento e indisponibilidade do banco/auditoria.
3. Completar a classificação tipada por capacidade, alvo e contexto; as regras atuais cobrem operações de alto risco conhecidas, mas ainda não representam uma classificação completa de remediações.
4. Implementar aprovação reforçada e políticas específicas para operações críticas (serviços, acesso remoto e reinicialização), além da confirmação individual já exigida para Bash/MCP/desconhecidas.
5. Decidir e implementar a autorização explícita para inicialização de processos MCP; atualmente o processo é gerenciado, mas sua inicialização não passa pelo hook de ferramenta.
6. Incluir a configuração efetiva/hash de templates de ferramentas customizadas (comando, script e HTTP) na tela e no vínculo da aprovação; hoje o nome e os argumentos normalizados são auditados, mas o template configurado fica fora do `InputDigest`.
7. Validar que todas as ferramentas adicionadas dinamicamente pelo SDK e por integrações futuras permanecem cobertas pelo hook obrigatório.
8. Adicionar testes explícitos de replay, alteração de parâmetros, expiração, cancelamento e indisponibilidade do banco/auditoria.
9. Validar a trilha de auditoria completa, incluindo resultado e verificação posterior.

**Estado:** a primeira barreira obrigatória está implementada na branch de desenvolvimento; a validação Windows e as lacunas acima continuam abertas. A branch `main` não foi alterada.

## Atualização de implementação — 28/12/2026

A aprovação humana agora recebe uma vinculação criptográfica da chamada completa, não apenas dos argumentos isolados. O SHA-256 (action_digest) inclui conversa, tarefa, agente, ferramenta, identificadores da execução e da chamada no SDK e o digest dos argumentos efetivos.

Antes de liberar a ferramenta após uma decisão humana, o broker consulta novamente o registro persistido e exige:
- decisão manual e estado aprovado;
- correlação exata e identificador de chamada não vazio;
- ferramenta, conversa, tarefa e agente inalterados;
- argumentos persistidos idênticos aos argumentos que aguardam execução;
- input_digest e action_digest iguais aos valores capturados antes da espera.

Qualquer divergência, impossibilidade de correlação ou falha na leitura bloqueia a execução. O registro é marcado como not_executed quando a divergência pode ser persistida. A decisão continua vinculada a um único registro pendente; uma segunda decisão retorna ErrAlreadyDecided.

Foram adicionados testes para digest por contexto/ferramenta/argumentos, rejeição de parâmetros ou contexto alterados, correlação ambígua, replay da decisão, cancelamento, timeout negado e indisponibilidade do banco. A suíte Linux usa PostgreSQL efêmero para executar os testes reais do fluxo SDK → hook → aprovação → execução; o runner Windows mantém os testes focados que não dependem de um PostgreSQL local.

**Limitações que permanecem abertas:** vincular também o digest da definição/configuração de ferramentas personalizadas (templates de comando, script e HTTP) à aprovação; formalizar e auditar a autorização administrativa de inicialização de processos MCP; e validar integralmente os cenários de execução e verificação pós-ação no Windows. Portanto, esta atualização fortalece o vínculo da aprovação, mas não declara o broker pronto para produção.

## Atualização de implementação — configuração de ferramentas e MCP

As definições de custom tools (command, script e HTTP) agora são canonicalizadas e recebem SHA-256. A aprovação mostra um resumo com segredos conhecidos redigidos; o digest completo, incluindo os valores originais da configuração, integra o action_digest e fica registrado na auditoria. Resumos incompletos ou maiores que o limite impedem a execução.

Ferramentas MCP também recebem o digest e o resumo redigido da configuração integral do servidor. A inicialização exige simultaneamente habilitação administrativa e visibilidade direta para o agente ou vínculo a uma skill visível. Configurações que não possam ser apresentadas integralmente não iniciam. Cada ferramenta MCP herda o digest do servidor, vinculando a aprovação à configuração efetivamente carregada. A inicialização usa o executor gerenciado e registra nos logs o digest e a autorização administrativa.

**Limitação restante:** a autorização de inicialização MCP está condicionada e registrada nos logs do servidor, mas ainda não existe um evento de ciclo de vida MCP separado em uma tabela persistente de auditoria. Também não há verificação independente obrigatória do estado do sistema após uma remediação; o estado atual registra o resultado informado pela ferramenta, que não equivale a confirmar o estado real do alvo.

## Contexto de execução vinculado à aprovação

O action_digest também incorpora o contexto de execução propagado pelo RunInfo de cada sessão: identificadores de tarefa, exploração e intenção, identificador da sessão, diretório de trabalho e diretório temporário. Esse contexto é armazenado na auditoria e apresentado na solicitação de aprovação. Alterar o contexto ou a definição da ferramenta invalida a correspondência da aprovação.
