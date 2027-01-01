# DEFINITECH Network Security — Arquitetura Windows nativa

Status: arquitetura aprovada para planejamento; auditoria ainda em andamento.
Branch de trabalho: `definitech/windows-native`.
Base preservada: `main`.

## 1. Decisão arquitetural

O produto será uma aplicação Windows nativa para Windows 10/11 e Windows Server, sem exigir VM, WSL2 ou Docker Desktop para sua operação normal.

O ARTEX será adaptado incrementalmente. Docker poderá existir apenas como integração opcional e explicitamente habilitada quando o usuário já dispuser de um runtime compatível. Nenhuma funcionalidade essencial da edição Windows poderá depender de contêiner Linux.

## 2. Fatos confirmados na base atual

- O backend é Go e o repositório já possui build Windows AMD64 e um `start.bat`.
- O frontend é Next.js; o modo estático é embutido no binário Go (`embedui`). Portanto, a interface atual é web local servida pelo backend, não um desktop GUI nativo.
- O comando de shell seleciona PowerShell quando `runtime.GOOS == windows`; em outros sistemas usa Bash.
- O banco de dados é PostgreSQL obrigatório. `config.PostgresDSN()` falha sem DSN e `server.NewManager` conecta explicitamente ao PostgreSQL. A descrição de SQLite em comentários do Dockerfile/entrada do comando está inconsistente com o código efetivo.
- O banco usa pgx, schema SQL e operações específicas de PostgreSQL, incluindo advisory locks e SQL com placeholders PostgreSQL. Trocar diretamente por SQLite não é uma alteração pequena.
- A proteção por comando atual usa cgroups/watchdog em Linux. Em Windows, o código atual não implementa amostragem de memória nem controle equivalente de árvore de processos; o encerramento depende de `taskkill`.
- O sandbox de ferramentas atual é baseado em Docker e sua imagem usa Debian, Bash, apt, Python, Node, Playwright/Chromium e ferramentas Linux. Não é uma dependência adequada para o modo nativo Windows.
- O gateway transparente existente contém dependências Linux (TUN/netstack/iptables e recursos associados); não deve ser exposto como funcionalidade Windows até existir uma implementação nativa testada.
- O workflow atual gera pacote Windows, mas não oferece uma matriz suficiente de testes de execução nativa Windows para validar a aplicação completa.

## 3. Arquitetura proposta

### 3.1 Aplicação e interface

- Backend Go compilado para Windows AMD64.
- Frontend estático embutido no executável.
- Um inicializador/launcher Windows controlará o ciclo de vida: verificar serviço, iniciar ou solicitar início, aguardar health check e abrir a interface local no navegador padrão.
- O instalador criará os atalhos e configurará os serviços necessários.
- A execução do serviço e a interface do usuário serão separadas: o serviço não dependerá de uma sessão interativa aberta.
- Dados, logs, certificados e configuração ficarão em diretórios apropriados de ProgramData, com ACLs restritivas; binários em Program Files. Não gravar dados mutáveis ao lado do executável.

### 3.2 Banco de dados

- Manter PostgreSQL como dependência suportada, pois a camada atual depende de semântica e SQL específicos do PostgreSQL.
- O instalador provisiona uma instância PostgreSQL dedicada ao produto. Não reutiliza nem modifica instâncias de terceiros; se o nome do serviço, a conta ou a porta dedicada estiver ocupada, interrompe a instalação.
- Credenciais e DSN devem ser provisionados de forma segura; não embutir senhas padrão no pacote.
- A inicialização deve validar conexão, versão, schema e permissões e apresentar erro operacional claro se a instância estiver indisponível.
- Avaliar versão suportada, atualização, desinstalação e recuperação do serviço antes de escolher o pacote de distribuição.

### 3.3 Execução segura de ferramentas

- Criar camada de execução Windows específica, usando APIs do Windows para Job Objects, limites de processo/memória quando suportados, encerramento de árvore e controle de handles.
- Cada execução terá timeout, limite de saída, limite de processos e escopo de diretório.
- Executar sem privilégio administrativo por padrão. Elevação será pontual, visível e vinculada a uma operação aprovada.
- Não conceder shell administrativo irrestrito ao agente/LLM.
- Manter allowlist de ações, validação de argumentos, consentimento explícito, logs de auditoria e verificação de pós-condição.
- Investigar Windows Sandbox/containers somente como recursos opcionais, sem torná-los requisito. A compatibilidade/licenciamento/edições suportadas deve ser verificada antes de adotá-los.

### 3.4 Ferramentas de segurança

- Criar catálogo de ferramentas com metadados de compatibilidade: Windows nativo, Windows com driver/elevação, opcional externo, indisponível.
- Priorizar binários Windows oficiais, assinados/verificados e versões fixadas.
- Não instalar indiscriminadamente ferramentas; o instalador deverá oferecer apenas dependências efetivamente necessárias e registrar versões/checksums.
- Para ferramentas sem implementação Windows viável, marcar a função como indisponível ou oferecer alternativa nativa testada. Não recorrer automaticamente a WSL/VM.
- Playwright/Chromium poderá ser executado como dependência Windows nativa, após validar instalação, atualizações, perfis isolados e execução sem privilégios excessivos.
- Python e Node não serão requisitos globais do sistema se puderem ser distribuídos isoladamente junto às ferramentas que realmente os exigirem.

### 3.5 Rede e gateway

- Não portar TUN/iptables por tradução superficial.
- Mapear funções do gateway e separar captura/inspeção HTTP(S), proxy explícito, interceptação e redirecionamento transparente.
- Priorizar proxy local explícito e integração com APIs nativas do Windows quando adequadas.
- Qualquer driver de captura/redirecionamento exigirá avaliação de assinatura, instalação, compatibilidade Windows 10/11/Server e risco operacional.
- Até existir alternativa testada, marcar gateway transparente Linux como indisponível na edição Windows.

### 3.6 Docker opcional

- Docker não será instalado automaticamente nem necessário para iniciar o produto.
- Se habilitado, detectar runtime e capacidades disponíveis e explicar limitações.
- Não presumir que Docker Desktop/WSL2 está presente em Windows Server ou em todas as edições Windows.
- Não executar imagens de terceiros não verificadas; preferir builds reproduzíveis a partir do código auditado.

## 4. Matriz inicial de compatibilidade

| Componente | Situação observada | Direção Windows |
|---|---|---|
| Backend Go | Build Windows existente | Manter e testar em runner Windows |
| Frontend Next.js | Export estático embutido | Manter interface web local |
| PostgreSQL | Obrigatório no código | Instalar/detectar serviço Windows |
| PowerShell | Já selecionado no Windows | Endurecer execução e compatibilidade |
| Bash/Linux scripts | Presentes em skills/build e dependências | Substituir por PowerShell ou ferramenta Windows |
| Sandbox Docker Linux | Debian + Bash + Python + Node + Chromium | Executor Windows isolado; Docker opcional |
| Limites de processos/memória | Incompletos no Windows | Job Objects e APIs Windows |
| Gateway TUN/iptables | Linux-only | Alternativa nativa ou recurso indisponível |
| Instalador/serviço/atalho | Não implementados pelo start.bat | MSI/EXE com serviço e launcher |
| CI Windows | Insuficiente | GitHub Actions windows-latest + testes reais |

## 5. Plano de trabalho

1. Concluir inventário de chamadas de shell, ferramentas, skills, caminhos e dependências de runtime.
2. Auditar os recursos de segurança do Windows e definir o mecanismo de isolamento sem VM.
3. Definir instalação, serviço, launcher, diretórios, permissões, atualização e remoção.
4. Criar workflow Windows para build, testes unitários, testes de integração e smoke test do executável.
5. Produzir protótipo mínimo que inicia backend, valida PostgreSQL, serve frontend e abre a interface.
6. Implementar proteção de processos e executor seguro.
7. Adaptar ferramentas e skills por compatibilidade.
8. Implementar instalador e testes em Windows 10/11 e Windows Server.
9. Somente depois avaliar recursos de rede avançados e integrações opcionais.

## 6. Critérios de aceite

- Instalação e desinstalação reproduzíveis em Windows suportado.
- Nenhuma dependência de Fedora, WSL2, VM ou Docker para o caminho principal.
- Serviços iniciam e param corretamente; launcher aguarda health check antes de abrir a interface.
- PostgreSQL é configurado sem credenciais padrão inseguras.
- Ferramentas executam sob limites e escopo, e descendentes são encerrados em timeout/cancelamento.
- Nenhuma ação de remediação ocorre sem aprovação explícita.
- Testes nativos passam em GitHub Actions Windows e em validação real das versões-alvo.
- Recursos Linux sem substituto são identificados claramente na interface.

## 7. Limites e decisões pendentes de auditoria

- Versões e distribuição do PostgreSQL para Windows.
- Inventário completo de ferramentas externas chamadas por cada skill e wrapper.
- APIs Windows para Job Objects, limites de memória, privilégios e captura de tráfego.
- Viabilidade de um instalador MSI/EXE e de atualização segura do serviço.
- Obrigações de distribuição da licença AGPL-3.0 e disponibilização do código-fonte correspondente.

## 8. Regras de segurança e escopo

- A análise e remediação ficam limitadas ao computador/servidor local onde o produto estiver instalado.
- Não implementar administração remota por WinRM/PowerShell Remoting ou SSH.
- Não executar correções de vulnerabilidades sem autorização explícita.
- Não publicar releases nem alterar a branch `main` sem autorização.
- Preservar funcionalidades e arquivos do upstream; adaptar incrementalmente e documentar remoções inevitáveis.


## 9. Auditoria ampliada de compatibilidade (27/12/2026)

Árvore completa da branch analisada: 1.059 entradas (arquivos e diretórios), sem truncamento da listagem.

### 9.1 Skills e runtimes

| Recurso | Dependências encontradas | Decisão para Windows |
|---|---|---|
| `skills/api-recon` | 6 scripts Python, 2 scripts JavaScript, Node/npm e dependências declaradas em `package.json`/lockfile | Manter scripts multiplataforma somente após testes Windows; empacotar runtime Python/Node isolado e dependências fixadas. Validar caminhos, subprocessos e certificados. |
| `skills/playwright-cli` | Playwright CLI, Node/npm, Chromium e comandos de shell/trampolins | Instalar versão fixada de Playwright e Chromium para Windows; executar sem administrador, com perfil temporário isolado e limites. Não usar `npx ...@latest` em runtime de produção. |
| `skills/scopesentry` | Integração com instância/serviço MCP ScopeSentry externo | Tratar como integração opcional; não bloquear instalação ou operação básica. Mostrar estado indisponível quando não configurado. |
| Sandbox Docker atual | Debian, Bash, Python 3.12, Node 22, Playwright/Chromium, nmap, nping, ping, curl, wget, git, jq, ripgrep, DNS utils, netcat, whois e bibliotecas de Chromium | Não transportar essa imagem como requisito. Criar catálogo de ferramentas Windows e instalar somente dependências necessárias, verificadas e versionadas. |

A árvore também contém scripts de deploy e administração Linux (`install.sh`, `update.sh`, `reset-password.sh`, `scripts/artex-sandbox-firewall.sh`, `scripts/deploy-lib.sh`), gateway Linux e diversos testes com sufixos/plataformas específicas. Esses scripts não podem ser chamados pelo caminho Windows. A distribuição Windows terá seus próprios scripts PowerShell/instalador; os originais upstream permanecem preservados.

### 9.2 Auditoria do executor atual

O código de `internal/toolguard` confirma:

- Windows inicia comandos por `powershell -NoProfile -NonInteractive -Command`.
- `proc_windows.go` não cria grupo de processos; encerra usando `taskkill /T /F /PID` e `Process.Kill()`.
- `killProcessIDs` é no-op em Windows.
- Não há Job Object, limite de processos ativos, limite de memória por árvore, nem encerramento garantido de descendentes fora da árvore reconhecida pelo `taskkill`.
- O executor atual configura timeout e captura de saída, mas o limite de memória efetivo e a contenção de processos Windows não equivalem ao cgroup Linux.
- A execução direta do PowerShell continua sendo um shell genérico; o filtro de comandos perigosos do SDK não substitui uma fronteira de autorização por ação. O produto Windows precisa de um broker de ações com allowlist e autorização separada para mudanças no sistema.

### 9.3 Projeto técnico do executor Windows

Implementação prevista, ainda não iniciada:

1. Criar Job Object exclusivo por invocação.
2. Configurar `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, limite de processos ativos, limite de memória por job e contabilização.
3. Criar processo suspenso, atribuí-lo ao Job Object antes de executar código, então retomar a thread primária. Se a atribuição falhar, encerrar o processo e falhar fechado.
4. Herdar apenas handles necessários; usar pipes com limite de saída, diretório de trabalho restrito e ambiente sanitizado.
5. Timeout/cancelamento fecha ou termina o Job Object, eliminando todos os descendentes associados.
6. Testar árvore de processos, subprocessos aninhados, processos que tentam escapar, limite de memória, PID, timeout, cancelamento, pipes bloqueados e execução simultânea.
7. Executar sob conta de serviço de privilégio mínimo; não conceder token administrativo ao processo do agente.

A API oficial de Job Objects oferece gerenciamento de grupos, limites e encerramento conjunto. A associação deve ocorrer antes do código não confiável começar, pois memória alocada antes da associação não é contabilizada retroativamente. Referências: Microsoft Learn — Job Objects e AssignProcessToJobObject.

### 9.4 PostgreSQL e provisionamento

- O provisionador `installer/install-postgresql.ps1` baixa o instalador oficial EDB em modo silencioso. O SHA-256 é fixado por versão e a assinatura Authenticode do fornecedor é verificada antes da execução.
- Windows Server 2025: PostgreSQL 18.7-4; Windows 10/11 e Windows Server 2019/2022: PostgreSQL 17.12-4; Windows Server 2016: PostgreSQL 15.20-4. Server 2012/2012 R2 não é suportado.
- A instância usa serviço `DEFINITECHPostgreSQL18`, `DEFINITECHPostgreSQL17` ou `DEFINITECHPostgreSQL15`, conta de serviço `DEFINITECHPostgres`, porta TCP 55432 e diretório de dados próprio em ProgramData. Escuta exclusivamente em `127.0.0.1`.
- O provisionador gera senhas criptograficamente aleatórias para a conta Windows, superusuário PostgreSQL e usuário da aplicação. Segredos temporários ficam em arquivo com ACL SYSTEM/Administrators e são removidos após provisionamento; a senha da aplicação fica no `config.json` protegido para LocalService/SYSTEM/Administrators.
- Cria usuário e database dedicados `definitech_ns`; não usa superusuário na conexão do ARTEX. pgAdmin e StackBuilder são excluídos.
- Não altera, reutiliza nem remove instâncias PostgreSQL preexistentes. Colisões de serviço, conta, diretório ou porta provocam interrupção segura.
- A atualização do PostgreSQL é operação separada, com verificação de compatibilidade e migração; atualizar o aplicativo não atualiza o banco automaticamente.

### 9.5 Instalador escolhido

Decisão preliminar: **NSIS para gerar um único instalador EXE**, sujeito a protótipo e validação.

Motivos:
- Licença zlib/libpng compatível com distribuição comercial, sem a taxa de manutenção comercial do WiX v5 ou a licença comercial do Inno Setup 7.
- Suporta instalação x64, tarefas personalizadas, atalhos, execução elevada e lógica de instalação/desinstalação.
- O instalador chamará comandos controlados do próprio serviço Go para registrar, iniciar, parar e remover o serviço; não delegará lógica crítica a scripts shell genéricos.
- Download de dependências externas só ocorrerá com versões fixadas, assinatura/checksum verificados e logs. O instalador NSIS solicita elevação e executa o provisionador PostgreSQL, que verifica o SHA-256 e a assinatura EDB antes de instalar.
- Avaliar MSI apenas se clientes corporativos exigirem implantação via GPO/Intune; nesse caso, revisar custo/licença do toolchain antes da escolha.

### 9.6 Licença e comercialização

O projeto está sob AGPL-3.0. A seção 13 exige que versões modificadas que ofereçam interação remota por rede disponibilizem aos usuários remotos acesso gratuito ao código-fonte correspondente da versão modificada. A distribuição de binários também aciona obrigações de disponibilização do código-fonte correspondente e avisos/licença conforme os termos aplicáveis. A estratégia comercial não deve prometer código fechado para um derivado do ARTEX sem análise jurídica especializada. A licença não impede cobrar por instalação, suporte, hospedagem ou serviços, desde que as obrigações de licença sejam cumpridas.

### 9.7 CI Windows e critérios adicionais

Workflow proposto em `windows-latest`, sem publicar release:

- Build frontend com lockfile e build Go para Windows AMD64.
- `go test ./...` em runner Windows com PostgreSQL de teste.
- Testes específicos de Job Objects e subprocessos.
- Inicialização do serviço e verificação do health endpoint.
- Smoke test da interface estática embutida.
- Instalação/desinstalação silenciosa do NSIS em máquina limpa de CI e verificação de serviços, atalhos e diretórios.
- Artefatos de CI internos para inspeção; nenhuma release pública automática.

## 10. Decisões consolidadas

1. Base de produto: ARTEX upstream; melhorias FailSafe serão avaliadas e portadas individualmente, nunca incorporadas às cegas.
2. Runtime principal: Go + frontend estático embutido + serviço Windows + launcher.
3. Banco: PostgreSQL local gerenciado, sem senha padrão e sem mexer em instâncias de terceiros.
4. Executor: Job Objects com processo suspenso e atribuição prévia; falha fechada se não conseguir aplicar limites.
5. Instalador: NSIS EXE como primeira opção, com serviço instalado pelo próprio binário.
6. Docker/WSL/VM: opcionais e fora do caminho padrão.
7. Ferramentas: matriz por recurso; não haverá promessa de paridade com Linux para ferramentas sem equivalente.
8. Gateway transparente: indisponível na primeira edição Windows; proxy explícito poderá ser avaliado separadamente.
9. Segurança: shell genérico não poderá autorizar sozinho mudanças administrativas; remediação continuará exigindo consentimento explícito do operador.
10. Branch e publicação: continuar em `definitech/windows-native`; `main` intocada e sem release pública.

## 11. Próxima etapa de engenharia

Concluir auditoria de pontos de entrada de processos e permissões do agente (Bash, ferramentas customizadas, MCP/stdio, scripts de skill e ações administrativas). Em seguida, implementar primeiro um protótipo isolado do executor Windows e seus testes automatizados, antes de integrar o restante do produto. O serviço/instalador só será implementado depois que esse limite de segurança estiver testado.


## 12. Auditoria dos pontos de entrada e fronteiras de autorização

Foram inspecionados os pontos de montagem de ferramentas, ferramentas customizadas, scripts Python, MCP stdio, hooks e sessões interativas.

### 12.1 Pontos de execução identificados

| Entrada | Comportamento atual | Requisito para a edição Windows |
|---|---|---|
| Bash principal | Passa por `toolguard.NewBash`, PowerShell no Windows, timeout e captura limitada | Migrar para executor Job Object; não permitir shell irrestrito como autoridade administrativa |
| Ferramenta customizada `command` | Renderiza comando e delega ao executor Bash | Preservar delegação, mas exigir política central não removível pelo usuário/agente |
| Ferramenta customizada `script` | Gera arquivo Python temporário e usa `toolguard.Run` | Job Object deve envolver Python e toda a árvore descendente; validar diretório temporário e ACL |
| MCP stdio | `server/mcpstdio.go` usa `exec.Command(command,args...)` e `cmd.Start()` diretamente quando não há sandbox Docker | Lacuna crítica: iniciar o servidor MCP dentro do mesmo executor Windows isolado; restringir executável, argumentos, ambiente, diretório e ciclo de vida |
| MCP HTTP/SSE | Cliente remoto via rede | Política de destinos, TLS e segredos; não é processo local, mas deve respeitar allowlist de endpoints |
| Shell interativo | Norma pode criar ferramentas PTY no processo de controle; código reconhece risco de exposição de segredos quando não há Docker | Desabilitado por padrão no Windows. Só reavaliar após isolamento por sessão/Job Object e separação real de privilégios |
| Scripts de skill | Podem invocar Python, Node e shells | Resolver interpretadores por caminho absoluto conhecido; executar sob executor isolado e catálogo de ferramentas |
| Ações de sistema/remediação | O hook atual depende de regras configuráveis no banco e pode permitir por padrão quando não há regra/julgamento | Criar política imutável de produto: nenhuma alteração de configuração do SO, serviço, firewall, registro, usuário ou arquivo protegido sem aprovação explícita e confirmação de escopo |

### 12.2 Lacunas de segurança que não podem ser herdadas

- `guard/guard.go` descreve as regras destrutivas/exfil como regras de interceptação configuráveis no banco; se não houver interceptor/regra aplicável e o juiz estiver desativado ou não conectado, o fluxo pode continuar permitido.
- O próprio comentário do código registra que o mecanismo de autorização de escopo RoE foi removido e que um substituto poderá ser adicionado depois.
- Ferramentas customizadas são criadas com decisão de permissão `Allowed()`; comandos são protegidos pelo executor Bash, mas a política de produto não pode depender apenas da permissão individual dessas ferramentas.
- O processo MCP stdio inicia diretamente no host e não passa por `toolguard.Run`; isso cria um caminho alternativo fora dos limites atuais.
- A montagem de ferramentas pode expor shell interativo em modo local quando habilitado; no Windows ele não será disponibilizado no MVP.
- A auditoria de chamadas de processo deve incluir não só `internal/toolguard`, mas também MCP stdio, atualizador, instalador/serviço, scripts de skills e quaisquer subprocessos criados por bibliotecas.

### 12.3 Broker de ações obrigatório

A edição Windows terá uma fronteira de execução centralizada (Action Broker), usada por Bash restrito, ferramentas customizadas, Python/Node, MCP stdio e tarefas de sistema:

1. **Ações somente leitura:** podem executar automaticamente dentro do catálogo permitido e limites de recursos.
2. **Ações com efeito colateral no escopo do usuário:** exigem prévia apresentação do plano e confirmação explícita.
3. **Remediação ou alteração administrativa:** sempre exige autorização explícita por ação, resumo do impacto e confirmação final; não pode ser autorizada por configuração genérica, regra de LLM ou permissão ampla.
4. **Ações fora do escopo local:** rejeitadas antes da execução; sem WinRM, SSH ou gerenciamento remoto.
5. **Ação sem classificação ou sem pós-condição verificável:** bloqueada por padrão.
6. **Auditoria:** registrar identidade da ação, parâmetros normalizados, usuário aprovador, horário, resultado, alterações observadas e evidência da pós-condição.
7. **Elevação:** broker não roda permanentemente como administrador. Uma operação que realmente precise de elevação usa helper separado, assinado, de escopo estreito e com token elevado apenas durante aquela ação.

O LLM nunca recebe o token do serviço nem acesso irrestrito ao processo administrativo. O shell do agente não poderá invocar o helper de elevação diretamente; somente ações tipadas e validadas poderão atravessar essa fronteira.

## 13. Milestones revisados

1. **Auditoria fechada:** inventário de todas as entradas de processo, ferramentas, skills, permissões, dependências e recursos Linux-only.
2. **Especificação do Action Broker:** catálogo inicial de ações, classificação de risco, aprovações, auditoria e pós-condições.
3. **Executor Windows isolado:** Job Objects, criação suspensa, limites, pipes, cancelamento e testes nativos.
4. **MCP e runtimes:** passar MCP stdio, Python, Node e subprocessos de skills pelo executor.
5. **Serviço e launcher:** separar serviço de controle da UI, conta de privilégio mínimo e health check.
6. **PostgreSQL e instalador:** provisionamento local sem credenciais padrão; NSIS e instalação/desinstalação.
7. **CI Windows:** testes nativos, integração, smoke, instalação e remoção em runner limpo.
8. **Matriz funcional:** habilitar apenas ferramentas Windows verificadas; gateway transparente e shell interativo permanecem desabilitados no MVP.


## 14. Revisão técnica do executor: detalhes confirmados no código

A leitura integral de `internal/toolguard/runner.go`, `background.go`, `bash.go`, `proc_windows.go`, `cgroup_other.go`, `server/mcpstdio.go` e dos testes atuais confirmou os seguintes pontos:

### 14.1 O executor comum já existe, mas o backend Windows é apenas um fallback

- `Run` centraliza timeout, captura limitada de stdout/stderr, watchdog de memória e encerramento.
- O caminho Linux associa o processo a cgroup durante a criação quando possível; o caminho não-Linux usa `cmd.Start()` simples.
- `proc_windows.go` deixa `setProcessGroup` vazio, usa `taskkill /T /F` e deixa `killProcessIDs` sem implementação.
- Os testes existentes de árvore de processos ignoram Windows; os testes de shell também pulam a sintaxe PowerShell.
- Assim, a troca correta é implementar o backend Windows em `startCommand`/lifecycle do executor compartilhado, preservando timeout, captura e interface de resultados. Não duplicar um segundo executor.

### 14.2 Processo em segundo plano

O helper de segundo plano é iniciado pelo gerenciador de tarefas e executa novamente o comando via `Run`. Em Linux, o pai pode manter o cgroup aberto para limpeza; no Windows, o caminho atual não tem escopo equivalente. A implementação Windows deve criar o Job Object dentro do helper, associar o shell e descendentes, e depender de `KILL_ON_JOB_CLOSE` quando o helper terminar ou for encerrado. Teste de cancelamento precisa provar que nenhum filho sobrevive ao encerramento do helper.

### 14.3 MCP stdio: processo de longa duração

O cliente MCP usa `exec.Command`, configura stdin/stdout/stderr pipes e chama `cmd.Start()` diretamente; o `Close` encerra somente `c.cmd.Process`. O caminho precisa de um supervisor de processo de longa duração:
- iniciar o processo suspenso e associá-lo a um Job Object antes de liberar sua thread;
- manter o handle do Job enquanto o MCP estiver conectado;
- fechar o Job e aguardar a saída ao desconectar, falhar a inicialização ou cancelar o contexto;
- limitar stderr e evitar bloqueio de pipes;
- aplicar o mesmo controle de ambiente, diretório e allowlist de executáveis.

### 14.4 Sequência de inicialização Windows

A sequência segura proposta é:

1. Criar Job Object não nomeado e configurar limites antes de criar o processo.
2. Criar processo com `CREATE_SUSPENDED`.
3. Associar o processo ao Job Object.
4. Se associação falhar, terminar o processo e retornar erro — nunca continuar sem limites.
5. Retomar a thread primária somente após associação bem-sucedida.
6. Manter handle aberto durante toda a vida do processo.
7. Em timeout/cancelamento/erro, chamar `TerminateJobObject` e aguardar o processo; fechar o handle como proteção adicional.

A API de Job Objects associa o processo aos limites e, por padrão, inclui os processos-filhos criados por ele. Limites de memória não contabilizam alocações anteriores à associação; portanto, criar suspenso e associar antes de executar código é requisito, não otimização. Em Windows 10 e Windows Server 2016 ou posteriores, jobs aninhados estão disponíveis; ainda assim, falha de associação por políticas do job pai deve ser tratada como falha fechada, sem fallback desprotegido.

### 14.5 Limites do Job Object

- `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`: elimina todos os processos associados quando o último handle do job é fechado.
- `JOB_OBJECT_LIMIT_ACTIVE_PROCESS`: impõe quantidade máxima de processos ativos.
- `JOB_OBJECT_LIMIT_JOB_MEMORY`: impõe limite de memória comprometida agregado do job, adequado ao limite por árvore.
- Consultar contadores do job para registrar pico/uso e motivo de encerramento.
- Não habilitar breakaway; não permitir que descendentes escapem do job.
- O timeout continua sendo aplicado por contexto Go; Job Object fornece a garantia de encerramento em árvore.

### 14.6 Dependências já disponíveis

O módulo já depende de `golang.org/x/sys v0.49.0`; portanto, não é necessário adicionar biblioteca externa para chamadas Win32. O backend poderá usar `golang.org/x/sys/windows`, condicionado à confirmação dos tipos e funções existentes nessa versão e aos testes no runner Windows.

## 15. Ajustes de produto e compatibilidade

### 15.1 PostgreSQL

A instalação silenciosa EDB existe, mas exemplos oficiais mostram senha padrão `postgres`; esse padrão não será usado. O instalador DEFINITECH deverá gerar uma senha aleatória, passar o segredo somente ao processo de setup e armazená-lo em arquivo protegido por ACL ou mecanismo de credenciais do Windows. O serviço deve escutar em loopback por padrão. Não assumir que todas as versões do PostgreSQL suportam todas as versões de Windows Server: escolher uma versão de banco com matriz de suporte vigente para cada Windows-alvo e validar na CI.

### 15.2 NSIS

A escolha de NSIS permanece. A licença não é uniforme em todos os módulos: código, plug-ins, documentação e exemplos são em geral zlib/libpng; o módulo bzip2 usa licença bzip2 e o módulo LZMA usa Common Public License 1.0. O instalador DEFINITECH deve usar a compressão zlib no primeiro pacote e registrar as licenças dos componentes incluídos. Plugins externos só entram após auditoria individual.

### 15.3 Testes de compatibilidade obrigatórios

- Windows 10 x64 e Windows 11 x64 em máquinas limpas.
- Windows Server 2019, 2022 e 2025, quando declarados suportados.
- Serviço instalado sem sessão interativa; UI iniciada somente na sessão do usuário.
- Serviço e agente executados por identidades distintas, sem compartilhar token administrativo.
- PostgreSQL local com autenticação, ACL e escuta loopback.
- Job Objects em execução normal e sob um Job Object pai (runner/ambiente corporativo); falha de associação deve ser explícita e segura.
- MCP stdio, Python, Node, shell foreground e background: cancelamento, timeout, árvore de processos, memória, processos ativos e pipes.
- Instalação, reparo, atualização e desinstalação preservando dados de usuário e nunca removendo PostgreSQL preexistente.

## 16. Referências oficiais verificadas

- Microsoft Learn — [Job Objects](https://learn.microsoft.com/pt-br/windows/win32/procthread/job-objects): limites, herança aos processos-filhos, encerramento conjunto e jobs aninhados.
- Microsoft Learn — [AssignProcessToJobObject](https://learn.microsoft.com/pt-br/windows/win32/api/jobapi2/nf-jobapi2-assignprocesstojobobject): direitos necessários, aplicação de limites e requisito de associação antes das alocações.
- Microsoft Learn — [JOB_OBJECT_BASIC_LIMIT_INFORMATION](https://learn.microsoft.com/pt-br/windows/win32/api/winnt/ns-winnt-jobobject_basic_limit_information): limite de processos ativos.
- PostgreSQL — [Windows installers](https://www.postgresql.org/download/windows/): instalador EDB, modos gráfico/silencioso e matriz de plataformas testadas.
- EDB — [Installing PostgreSQL on Windows](https://www.enterprisedb.com/docs/supported-open-source/postgresql/installing/windows): requisitos de instalação e privilégios administrativos.
- NSIS — [License](https://nsis.sourceforge.io/License): licenças distintas dos módulos de compressão e permissões de uso comercial.


## 17. Primeiro protótipo Windows implementado (validação pendente)

Foi iniciado o primeiro incremento funcional do executor, sem alterar `main`:

- Novo `internal/toolguard/cgroup_windows.go`: cria Job Object, configura `KILL_ON_JOB_CLOSE`, limite agregado de memória comprometida e limite de processos ativos.
- A inicialização do processo usa `CREATE_SUSPENDED`, associa o processo ao Job Object e só então retoma a thread primária.
- Se a criação/configuração/associação do Job Object ou a retomada falhar, o processo é encerrado e a execução falha fechada.
- `runner.go` usa o encerramento do Job Object no Windows em vez de depender de snapshots de PID e `taskkill` para encerrar descendentes.
- O helper de execução em segundo plano cria seu próprio Job Object; se o helper morrer, o fechamento do handle elimina os processos associados.
- Novo `internal/toolguard/process.go`: adiciona ciclo de vida gerenciado para processos de longa duração.
- `server/mcpstdio.go` passa a iniciar e encerrar processos MCP stdio pelo ciclo de vida gerenciado, removendo o caminho direto `cmd.Start()`/kill isolado do Windows.
- Testes Windows iniciais cobrem timeout com processo descendente, criação do Job Object e fechamento de processo gerenciado.
- Novo workflow `.github/workflows/windows-native-ci.yml` compila o servidor e executa os testes do pacote no runner Windows 2022.

### Limitações explícitas deste primeiro incremento

1. A identificação específica de encerramento por limite de memória ainda não foi implementada: o limite agregado é imposto pelo kernel, mas a resposta ainda pode aparecer como término anormal, sem classificação `MemoryKilled`.
2. A enumeração da thread primária após criação suspensa precisa ser validada em runner Windows real e sob jobs pai corporativos. Qualquer falha é tratada como erro e não libera o processo.
3. MCP stdio foi migrado; ferramentas de terceiros, executores de skill e outras chamadas de subprocesso ainda precisam ser auditadas para garantir que não exista outro caminho direto fora do supervisor.
4. A execução Windows nativa ainda não foi validada. O resultado do workflow deve ser considerado obrigatório antes de ampliar o uso do executor.
5. O limite de memória do Job Object mede memória comprometida agregada, não RSS. A interface deve descrever corretamente esse limite e não chamá-lo de RAM física.


## 18. Inventário final dos scripts de instalação e build

A árvore contém apenas três skills; as três pastas foram inventariadas. Também foram verificados todos os scripts operacionais versionados:

| Arquivo | Finalidade atual | Tratamento Windows |
|---|---|---|
| `build.sh` | Build multi-OS, staging de frontend, empacotamento ZIP e compressão UPX | Manter para Unix; CI Windows usa workflow PowerShell equivalente e gera artefato nativo |
| `dev.sh` | Inicia Next dev e backend em paralelo via Bash | Não usar; desenvolvimento Windows será por comandos PowerShell/documentados |
| `install.sh` | Instalação local ou Docker em Linux/macOS, com configuração por shell | Não usar no Windows; substituído por NSIS + provisionador Go |
| `update.sh` | Atualização e rollback de implantação Docker, com Bash e deploy-lib | Não usar no Windows; atualizador nativo será separado e assinado |
| `reset-password.sh` | Reset administrativo PostgreSQL por psql ou Docker | Não usar no Windows; reset será função autenticada da UI/serviço, sem shell de produção |
| `scripts/deploy-lib.sh` | Biblioteca de implantação, backup/rollback, Docker e permissões Unix | Não portar integralmente; manter para implantação Linux/Docker |
| `scripts/deploy_test.sh` | Testes Bash de implantação Docker e firewall | Executar somente em runner Linux; testes do instalador Windows serão PowerShell |
| `scripts/artex-sandbox-firewall.sh` | iptables, rotas, Docker e gateway Linux | Linux-only; nenhuma chamada na edição Windows |
| `start.sh` | Supervisor POSIX para reiniciar processo | Linux/macOS only |
| `start.bat` | Supervisor simples de `artex.exe` | Compatível como entrada provisória; substituído pelo launcher/serviço Windows quando instalador estiver pronto |
| Scripts API Recon | Python + Node; scraping, mapas de rotas, runtime harvest | Manter apenas após validar dependências, paths e execução pelo supervisor |
| Playwright CLI | Node/npm, browser binaries e CLI | Instalação isolada, versão fixada e navegador Windows verificado |

A edição Windows não executará `install.sh`, `update.sh`, `reset-password.sh`, `deploy-lib.sh`, `deploy_test.sh` ou o firewall iptables. Os arquivos upstream serão preservados para as plataformas originais. Isso evita que a distribuição Windows herde caminhos Docker/Linux e evita remover funcionalidades do upstream.

## 19. CI Windows: build real da aplicação

O workflow foi ampliado para reproduzir o build de distribuição, não apenas compilar o backend:

1. Go 1.26.10 em runner Windows 2022.
2. Node.js 22 e `npm ci` usando o lockfile.
3. `npm run build:static`.
4. Copiar `web/out` para `server/webui/dist`.
5. Testar o pacote `internal/toolguard` no Windows.
6. Compilar `./cmd/artex` com `-tags embedui`, incluindo a interface estática no executável.
7. Verificar a existência e o tamanho do binário.

O workflow não publica releases. O executável é apenas artefato de CI para validação. O build de instalação ainda exigirá assinatura, PostgreSQL, serviço Windows e testes de instalação/desinstalação.


## 20. Serviço Windows, identidade e diretórios de produção

A inspeção de `cmd/artex/main.go`, `config/config.go`, `server/auth.go` e `selfupdate/bootstrap.go` definiu requisitos que precisam ser atendidos antes do instalador:

### 20.1 Separação de serviço e interface

- O backend roda como serviço Windows, sem sessão interativa e sem janela.
- A interface permanece embutida no executável Go e é aberta pelo launcher no navegador padrão do usuário.
- O listener da edição Windows deve usar `127.0.0.1:8787` por padrão; não escutar em todas as interfaces.
- O launcher verifica o serviço, solicita início se estiver parado e aguarda o health endpoint antes de abrir o navegador.
- O serviço recebe STOP/SHUTDOWN pelo Service Control Manager e cancela o contexto de execução; não depender de Ctrl+C ou sinal POSIX.

### 20.2 Identidade e privilégios

- Serviço principal sob `NT AUTHORITY\LocalService`, não LocalSystem e não Administrador.
- O serviço não recebe token administrativo permanente.
- Ações administrativas futuras atravessam helper/broker separado, assinado, de escopo estreito e com elevação pontual aprovada pelo operador.
- Launcher executa como usuário interativo; não elevar o aplicativo inteiro.
- O instalador configura permissões de serviço para que usuários locais possam consultar/iniciar o serviço, mas não alterar configuração, binário ou parâmetros.

### 20.3 Diretórios

| Conteúdo | Localização | ACL |
|---|---|---|
| Binários, DLLs e frontend embutido | `%ProgramFiles%\DEFINITECH\Network Security\` | Administrators/SYSTEM: modificar; serviço/usuários: leitura e execução |
| Configuração | `%ProgramData%\DEFINITECH\Network Security\config.json` | Administrators/SYSTEM e identidade do serviço; sem leitura por usuários comuns |
| Banco/artefatos locais, JWT key e logs | `%ProgramData%\DEFINITECH\Network Security\data\` | Somente serviço, Administrators e SYSTEM |
| Skills instaladas | `%ProgramFiles%\DEFINITECH\Network Security\skills\` | Serviço: leitura e execução; escrita somente por instalador/administradores |
| Cache/temporários | subdiretório temporário protegido em ProgramData | Serviço: controle total; limpeza por política |

O serviço não pode tentar gravar `jwt.key`, `config.json`, logs ou dados ao lado do executável em Program Files. No Windows, `config.BaseDir()` e `config.Path()` apontam para ProgramData; o host SCM passa o diretório `data` de ProgramData para `runWithContext`, e `server.New` recebe ProgramData como `keyDir`. As skills ficam em Program Files, somente leitura para o serviço.

### 20.4 Atualizações

O atualizador interno atual troca `artex.exe` e usa arquivos `.new/.old` no diretório do binário. Isso não é compatível com serviço LocalService e Program Files somente leitura. Na edição Windows:
- desabilitar self-update do processo de serviço e esconder/bloquear as ações de atualização/rollback internas;
- atualização, reparo e rollback serão feitos pelo instalador NSIS elevado;
- o instalador para o serviço, substitui os binários, preserva configuração e banco e inicia o serviço novamente; assinatura Authenticode do pacote DEFINITECH ainda depende de certificado de publicação;
- dados, JWT key, configuração e PostgreSQL não serão removidos nem atualizados silenciosamente.

### 20.5 Dependência PostgreSQL

O provisionador instala e valida a instância PostgreSQL dedicada antes de registrar o serviço ARTEX. O NSIS configura dependência SCM entre ARTEX e o serviço PostgreSQL DEFINITECH. O provisionador aguarda `pg_isready`, cria o usuário/database, testa a conexão da aplicação e limita a escuta a loopback. No reparo, valida a instância existente sem trocar credenciais nem sobrescrever dados. Na desinstalação, o serviço PostgreSQL é parado e definido como manual; binários e cluster são preservados para proteger os dados.

### 20.6 Implementação prevista

Usar `golang.org/x/sys/windows/svc` e `svc/mgr` já fornecidos pela dependência `golang.org/x/sys`. Criar modo serviço no executável e comandos de instalação/remoção controlados pelo NSIS. A UI/launcher não será executada dentro do processo do serviço.


## 21. Alerta de dependências frontend

A primeira execução de `npm ci` no runner Windows informou **28 vulnerabilidades transitivas/diretas** no conjunto instalado: 9 moderadas, 16 altas e 3 críticas.

- Nenhuma atualização automática foi executada.
- `npm audit fix` não será executado automaticamente, pois pode alterar versões e comportamento da aplicação.
- O workflow agora coleta o relatório detalhado de `npm audit --json` sem falhar apenas pela existência de advisories.
- A lista de pacotes, caminhos de dependência, versões corrigidas e impacto funcional será analisada antes de propor uma atualização. A correção de vulnerabilidades continuará condicionada à autorização explícita já definida para este projeto.
