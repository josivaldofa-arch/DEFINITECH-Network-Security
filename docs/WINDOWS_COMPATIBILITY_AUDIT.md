# Auditoria de compatibilidade — Windows nativo

Branch: `definitech/windows-native`
Data: 27/12/2026
Escopo: leitura estática do código upstream no fork. Nenhuma execução de binários Windows foi realizada nesta etapa.

## Decisões técnicas decorrentes da auditoria

1. Não habilitar execução local irrestrita como substituto do sandbox Docker. O modo local atual executa PowerShell diretamente no contexto do serviço e, portanto, não constitui uma fronteira de segurança adequada para ferramentas controladas por agente.
2. A edição Windows precisa de um executor isolado próprio antes de habilitar ferramentas de shell ou scripts. A direção de pesquisa será AppContainer/restricted token + Job Objects + ACLs de workspace e política de rede; Job Objects sozinhos controlam recursos e ciclo de vida, mas não isolam o acesso ao sistema.
3. O Docker Linux permanece opcional. A imagem atual é Debian/Linux e não deve ser usada como requisito do Windows nativo. Windows containers também não garantem compatibilidade com a imagem Linux.
4. O modo gateway transparente deve permanecer desativado/indisponível na primeira edição Windows até haver substituto nativo testado.
5. PostgreSQL é a fonte de dados obrigatória no código atual. SQLite citado em comentários de `cmd/artex/main.go` e `Dockerfile` está desatualizado/inconsistente; `server.NewManager` chama `pgdb.DSN()` e `pgdb.Open()`.

## Inventário confirmado

### Execução de comandos e processos

- `internal/toolguard/bash.go` chama PowerShell no Windows via `powershell -NoProfile -NonInteractive -Command`; Bash é usado nos demais sistemas.
- Quando Docker sandbox está ativo, o mesmo wrapper executa `bash -c` dentro do contêiner. Essa rota não funciona com a imagem Debian/Linux sem runtime Linux.
- `internal/toolguard/proc_windows.go` não cria Job Object nem grupo de processos. A interrupção usa `taskkill /T /F` e `Process.Kill()`; `killProcessIDs` é vazio.
- `internal/toolguard/cgroup_other.go` desativa os limites de cgroup fora do Linux.
- `internal/toolguard/proc_other.go` desativa o watchdog de memória fora das plataformas Linux/macOS/BSD suportadas.
- `runner.go` tem lógica genérica de timeout e limite de saída, mas o Windows atualmente não oferece enforcement equivalente de memória/PIDs por comando.
- A configuração padrão de limite é 2048 MiB, timeout 120 s, máximo 600 s e 256 PIDs; no Windows, os limites de memória/PIDs não são efetivamente impostos pelo código atual.

### Sandbox

- `internal/sandbox/types.go` define apenas `local` e `docker`.
- `ConfigFromEnv` seleciona Docker somente quando `ARTEX_SANDBOX_MODE=docker`; caso contrário, seleciona `local`.
- `ModeLocal` não cria um ambiente isolado: o comando roda no host. Não pode ser tratado como sandbox seguro.
- `ModeDocker` usa Docker Engine API, imagem Debian e diretórios/paths POSIX. O código de montagem, proxy e rede presume paths e comportamento de contêiner Linux.
- `Dockerfile.sandbox` instala Debian, Python 3.12, Node 22, npm/npx, Playwright MCP/CLI, Chromium, Nmap, curl/wget, ripgrep, git, jq, DNS/network utilities e dependências Python `requests`, `httpx`, `beautifulsoup4`, `pyyaml`.
- A imagem executa como usuário Linux UID/GID 1000 e usa capabilities Linux para Nmap/ping. Não existe equivalente direto em Windows sem adaptação e avaliação de privilégios.

### Skills incluídas

- `api-recon`: scripts Python (`harvest_static.py`, `spider_mpa.py`, `build_perm_tree.py`, `extract_route_map.py`, `test_user_agent.py`) e scripts Node/Playwright (`runtime_harvest.js`, `preload.js`). A documentação contém comandos Bash/GNU grep/sed/head e pressupõe Python + Node + browser.
- `playwright-cli`: depende do CLI Playwright, Node/npm e browser Chromium. O uso pode ser adaptado para Windows, mas a instalação e os caminhos do browser precisam de validação.
- `scopesentry`: documenta integração com serviço MCP remoto por HTTP; não é dependência local do runtime.
- A árvore do repositório contém 3 skills; não há outras skills na pasta `skills/` nesta revisão.

### Banco de dados e interface

- `server.NewManager` declara PostgreSQL como fonte única e obrigatória, chama `pgdb.DSN()` e `pgdb.Open()`.
- `config.PostgresDSN()` exige `ARTEX_PG_DSN` ou configuração equivalente em `config.json`; não há fallback SQLite.
- `docker-compose.yml` usa PostgreSQL 16 e separa usuário de aplicação do superusuário.
- Frontend é Next.js 16 / React 19; `web/package.json` fornece `build:static`, e o build embute os arquivos estáticos no servidor Go. Não requer Node em runtime quando o frontend já está embutido.
- A interface é servida pelo backend HTTP local. O upstream não é um desktop GUI nativo; o launcher Windows poderá abrir a URL local no navegador padrão.

### CI e empacotamento

- `build.sh` é Bash e usa ferramentas Unix como `rsync`; não é um pipeline Windows nativo.
- `start.bat` supervisiona o processo, mas não instala serviço, não configura PostgreSQL, não cria atalhos e não implementa isolamento.
- `release.yml` gera artefato Windows por cross-compilation; isso não comprova runtime funcional no Windows.
- Não há ainda workflow que rode testes de integração/smoke do executável em `windows-latest`.

## Matriz de decisão de recursos

| Recurso | Situação atual | Decisão para Windows |
|---|---|---|
| Backend Go | Cross-build existente | Preservar; validar em runner Windows |
| Frontend | Next estático embutido | Preservar |
| PostgreSQL | Obrigatório | Serviço PostgreSQL nativo Windows |
| PowerShell | Shell já selecionado | PowerShell 7 ou Windows PowerShell? validar; não assumir equivalência |
| Execução isolada | Docker Linux ou modo local sem isolamento | Implementar executor Windows seguro antes de expor shell |
| Timeout | Implementado no runner | Preservar e testar |
| Memória/PIDs | Sem enforcement Windows | Job Objects e APIs de processo; testes de limites |
| Encerramento de descendentes | taskkill best-effort | Job Objects com KILL_ON_JOB_CLOSE |
| API Recon | Python + Node + Playwright e comandos GNU | Empacotar runtimes/CLI Windows e adaptar scripts |
| Nmap | Linux package/capabilities | Verificar build oficial Windows, Npcap e instalação/driver |
| Gateway transparente | TUN/iptables Linux | Indisponível inicialmente; avaliar alternativa nativa |
| Docker sandbox | Imagem Debian Linux | Opcional, não requisito; não usar WSL2 implicitamente |
| Launcher/serviço/instalador | Ausentes | Criar serviço Windows e launcher/instalador |

## Sequência de implementação (próximo ciclo)

1. Criar pacote Windows para gestão de processos com Job Objects, handles herdáveis controlados e encerramento determinístico; cobrir com testes Windows.
2. Projetar executor de baixa confiança: AppContainer/restricted token, workspace com ACL dedicada, deny-by-default de acesso a dados/configurações do serviço, política de rede e logs.
3. Integrar executor ao `toolguard`; falhar fechado quando o isolamento não puder ser estabelecido. Nunca degradar silenciosamente para PowerShell no contexto do serviço.
4. Fazer inventário individual das ferramentas efetivamente invocadas pelos prompts/skills e classificar: Windows nativo, Windows com driver/admin, substituível, indisponível.
5. Adaptar os scripts Python/Node para caminhos Windows e comandos portáveis; remover dependência de grep/sed/bash nos fluxos Windows.
6. Implementar serviço Windows, launcher, health check e instalador.
7. Criar GitHub Actions `windows-latest` com build, testes e smoke tests.

## Condições de segurança

- Job Objects não são sandbox de segurança: apenas gestão de processos/recursos.
- AppContainer/restricted token precisa de protótipo e teste de compatibilidade; não afirmar isolamento até comprovar ACL, rede, processos filhos e acesso a credenciais.
- Não dar ao serviço privilégios administrativos para simplificar a implementação.
- Operações que necessitem elevação devem ser explícitas, restritas, auditadas e aprovadas pelo operador.
- Não executar remediações automaticamente.
- Não suportar administração remota por WinRM/SSH.
- Não remover funcionalidades upstream sem justificar e documentar.

## Limitações desta auditoria

Esta é uma auditoria estática do código e manifests disponíveis no GitHub. Ainda faltam builds e testes executados em Windows 10/11/Server, validação de instaladores de dependências, compatibilidade de drivers e testes de isolamento em máquina Windows real.
