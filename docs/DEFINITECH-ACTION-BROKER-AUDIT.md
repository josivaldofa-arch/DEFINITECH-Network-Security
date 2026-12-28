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
