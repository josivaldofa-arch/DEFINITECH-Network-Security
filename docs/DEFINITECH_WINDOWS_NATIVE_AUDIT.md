# DEFINITECH Network Security — Auditoria e arquitetura Windows nativa

**Status:** auditoria inicial concluída; arquitetura proposta; implementação ainda não iniciada.  
**Branch:** `definitech/windows-native`  
**Base:** fork do ARTEX original, licença AGPL-3.0.

## 1. Objetivo e limites do produto

Transformar o ARTEX em um aplicativo nativo para Windows 10/11 e Windows Server, sem exigir máquina virtual ou WSL. O aplicativo deverá:

- instalar e iniciar os serviços locais necessários por meio de um instalador;
- abrir a interface DEFINITECH em verde-escuro e amarelo, com menu lateral;
- executar verificações de segurança no computador local e em ativos/rede explicitamente autorizados pelo operador;
- apresentar evidências, riscos e um plano de correção;
- executar cada correção somente após autorização explícita;
- limitar a remediação ao computador/servidor onde o produto está instalado;
- não implementar administração remota por WinRM, PowerShell Remoting ou SSH.

A aplicação não deverá obter privilégios administrativos irrestritos para o agente de IA. Elevação será feita por uma operação específica, aprovada e auditada.

## 2. Resultado da auditoria do ARTEX

### 2.1 Componentes reaproveitáveis

- Backend Go em `cmd/artex`, com interface HTTP e frontend incorporado.
- Frontend Next.js/React, configurado para exportação estática.
- Banco principal PostgreSQL por meio de pgx; o banco não é opcional na inicialização atual.
- Armazenamento local SQLite para partes do registro de tráfego.
- Motor de agentes, inventário, tarefas, evidências, achados e interface.
- Já existe `internal/toolguard/proc_windows.go`, mas ele apenas usa `taskkill /T /F` para encerrar a árvore de processos.
- O workflow de release já gera um ZIP Windows AMD64 por compilação cruzada, mas o smoke test executado nele valida somente Linux AMD64.

### 2.2 Bloqueios e incompatibilidades encontrados

| Área | Estado atual | Consequência |
|---|---|---|
| Instalação | Scripts principais são Bash/Linux; não há MSI/EXE instalador Windows | Criar fluxo de instalação nativo |
| Build | `build.sh` usa Bash, rsync e zip | Criar pipeline Windows próprio |
| Banco | PostgreSQL obrigatório; exemplo de configuração aponta para PostgreSQL | Instalar/configurar PostgreSQL nativo, sem Docker |
| Sandbox | Modo Docker executa ferramentas em contêiner Linux | Não pode ser requisito do produto Windows |
| Shell | Execução local seleciona PowerShell, mas a ferramenta e instruções do agente ainda derivam de uma ferramenta chamada Bash | Adaptar schema, prompts, skills e comandos para PowerShell |
| Ferramentas | Dockerfile de sandbox instala ferramentas Linux, Python, Node e Playwright/Chromium | Validar e empacotar versões Windows individualmente |
| Recursos | Monitoramento de memória/processos por cgroups e leitura de /proc | Implementar limites e métricas com APIs Windows |
| Tráfego | Gateway usa TUN, iptables, SO_ORIGINAL_DST e interceptação transparente Linux | Substituir por proxy explícito; não prometer interceptação transparente equivalente |
| Métricas | `system_metrics_unsupported.go` desativa métricas fora do Linux | Criar implementação Windows |
| Testes | Workflow atual não executa testes nativos Windows | Adicionar CI em runner Windows e testes de integração |

O Docker Desktop em modo Linux não será usado como solução padrão: além de exigir componentes adicionais, sua execução de contêineres Linux no Windows introduz uma camada de virtualização, incompatível com o requisito de não depender de VM.

### 2.3 Dependências e ferramentas observadas

O ambiente Linux atual instala, entre outros, Bash, Python 3.12, Node.js 22/npm, Playwright MCP/CLI com Chromium, Nmap, ferramentas de rede e utilitários GNU. Não se deve presumir que o binário Linux de qualquer ferramenta funcionará no Windows.

A migração manterá apenas ferramentas com distribuição Windows nativa validada. Cada dependência será fixada por versão, origem oficial, hash SHA-256 e licença. Ferramentas sem versão Windows confiável serão marcadas como indisponíveis, não simuladas por WSL/VM.

### 2.4 Banco de dados

O backend principal chama `db.Open` e conecta ao PostgreSQL; não é um produto SQLite-only. A função de inicialização tenta criar o banco quando necessário, mas a instalação de produção deve preparar previamente o banco e um usuário de aplicação com privilégios mínimos. O usuário da aplicação não deve ser superusuário PostgreSQL.

A documentação da EDB confirma instalação Windows em modo unattended, com diretório de dados, porta, nome de serviço e conta de serviço configuráveis. O instalador DEFINITECH deverá usar o instalador oficial e verificar a criação/saúde do serviço antes de configurar o backend.

## 3. Arquitetura Windows proposta

### 3.1 Distribuição

- Backend Go compilado nativamente para Windows AMD64.
- Frontend Next.js exportado como arquivos estáticos e incorporado ao backend Go.
- Instalador bootstrapper EXE/MSI para aplicação e pré-requisitos.
- PostgreSQL instalado como serviço Windows nativo, sem Docker.
- Serviço do backend com inicialização sob demanda pelo atalho da Área de Trabalho.
- Pequeno launcher Windows: inicia/verifica o serviço, aguarda `/api/health` em loopback e abre a interface no navegador padrão.
- Dados, configurações e logs em diretórios protegidos sob `%ProgramData%\DEFINITECH\Network Security`; binários sob `%ProgramFiles%\DEFINITECH\Network Security`.
- Listener da interface e do banco limitado a loopback por padrão. Não abrir portas de administração na rede local automaticamente.

### 3.2 Banco e serviços

- Instalar PostgreSQL nativo usando o instalador oficial EDB em modo unattended.
- Criar senha aleatória forte para o superusuário de instalação e credenciais separadas para o usuário de aplicação.
- Criar banco e usuário de aplicação durante a instalação; conceder somente os privilégios necessários ao schema.
- Não armazenar segredos em arquivos de log, argumentos de processo ou repositório.
- Backend executado como serviço Windows com conta de privilégio mínimo e ACLs explícitas apenas para dados, logs e diretórios de trabalho.
- O launcher não terá privilégio administrativo permanente.

### 3.3 Execução segura de ferramentas

O modo Docker Linux será substituído por um executor nativo Windows:

1. Processo worker separado do serviço principal.
2. Diretório de trabalho isolado por tarefa, com ACLs e validação de caminhos/symlinks.
3. Token restrito/AppContainer como camada de isolamento a validar em protótipo.
4. Windows Job Objects para controlar a árvore de processos, encerrar descendentes e aplicar limites de memória, quantidade de processos e tempo.
5. Encerramento de todos os processos do Job ao cancelar ou fechar a tarefa.
6. Lista permitida de executáveis e argumentos para ações privilegiadas; nenhuma elevação genérica para o LLM.
7. Escopo de ativos autorizado, visível e auditável antes de qualquer varredura.
8. Correções apresentadas como plano legível e executadas uma a uma somente após consentimento explícito, com verificação posterior e reversão quando tecnicamente possível.

Job Objects são uma API nativa do Windows para agrupar processos, aplicar limites e terminar o grupo. Eles não substituem sozinhos o isolamento de arquivos e rede; por isso serão combinados com token restrito/AppContainer, ACLs e controles de ferramenta. A força real do isolamento será testada antes de habilitar execução autônoma.

### 3.4 Shell e scripts

- Não chamar PowerShell de Bash nem apresentar comandos Bash ao modelo quando o executor for Windows.
- Criar uma ferramenta Windows explícita para PowerShell 5.1 (disponível no Windows 10/11 e Windows Server compatíveis) e, quando instalado, PowerShell 7.
- Atualizar descrições, schemas, prompts e skills para sintaxe PowerShell.
- Scripts Python só serão oferecidos quando Python Windows estiver instalado e validado.
- Node.js e Playwright/Chromium serão dependências opcionais, com verificação de versão e suporte Windows.
- Não oferecer shell irrestrito como caminho para contornar políticas de escopo, permissões ou aprovações.

### 3.5 Ferramentas de rede e captura

- Nmap e ferramentas Go do ecossistema ProjectDiscovery serão avaliados individualmente para Windows AMD64; cada release terá hash e teste.
- Npcap será opcional. A licença gratuita é limitada e não concede, em regra, redistribuição por fornecedores de software. O instalador não incorporará nem redistribuirá Npcap sem licença OEM apropriada; poderá detectar a ausência e orientar a instalação oficial.
- O primeiro modo de captura será proxy HTTP/HTTPS explícito, configurado somente para os processos/ferramentas do produto.
- Não será prometida captura transparente de todo o tráfego do Windows nesta versão. Isso exigiria uma solução Windows específica e, potencialmente, driver/filtros de baixo nível.
- TUN, iptables, roteamento transparente Linux e gateway Linux não serão portados como se fossem compatíveis com Windows.

### 3.6 Métricas Windows

Implementar coleta de CPU, memória, discos e métricas do worker usando APIs Windows nativas. O painel deve indicar claramente quando uma métrica não puder ser coletada, sem apresentar zero como se fosse um valor real.

### 3.7 Identidade visual

Reaproveitar a identidade DEFINITECH do emissor NFS-e: verde-escuro, amarelo, menu lateral e interface profissional, moderna e organizada. A identidade ARTEX original não será mantida como identidade final do produto.

## 4. CI/CD e qualidade

Criar workflow dedicado em `windows-latest` para:

1. instalar versão de Go definida pelo `go.mod` e Node.js suportado;
2. executar `npm ci`, testes e exportação estática do frontend;
3. compilar o backend Windows AMD64 com frontend incorporado;
4. executar `go test ./...` e testes específicos Windows;
5. executar smoke test do executável e teste de inicialização com PostgreSQL;
6. empacotar instalador e artefatos;
7. gerar SHA-256 e SBOM;
8. publicar artefatos de CI sem criar Release pública automaticamente.

A pipeline Linux existente não será removida. Releases só serão publicadas após validação e autorização do responsável pelo projeto. Assinatura Authenticode será adicionada quando houver certificado de assinatura.

## 5. Licenciamento e distribuição comercial

O fork herda AGPL-3.0. A AGPL impõe obrigações de disponibilização do código-fonte correspondente a quem recebe o programa e, na hipótese de uso modificado pela rede, aos usuários que interagem remotamente com ele. Portanto, não se deve planejar uma versão fechada/proprietária baseada neste fork sem análise jurídica e autorização/licenciamento compatível. É possível estudar um modelo comercial de distribuição/serviço mantendo as obrigações da licença, ou avaliar uma reimplementação independente para componentes que não possam ser distribuídos sob AGPL.

Dependências adicionais terão inventário de licenças próprio. Npcap não será redistribuído sem direito OEM.

## 6. Fases de implementação

1. **Auditoria e baseline:** preservar a `main`, criar testes e registrar limitações por subsistema.
2. **Protótipo Windows:** compilar backend/frontend, validar PostgreSQL nativo, shell PowerShell e inicialização como serviço.
3. **Executor seguro:** Job Objects, token restrito/AppContainer, limites e testes de escape/cancelamento.
4. **Ferramentas:** instalar/validar ferramentas Windows, scripts Python/Node e Playwright; remover recursos Linux indisponíveis da interface Windows.
5. **Interface e métricas:** identidade DEFINITECH e métricas nativas.
6. **Instalador:** PostgreSQL, serviço, ACLs, launcher, atalho e desinstalação sem apagar dados do usuário por padrão.
7. **Validação:** Windows 10/11 e Windows Server em máquinas de teste, testes de upgrade, reparo, desinstalação, permissões, rede e remediação.
8. **Entrega:** artefato pronto para teste em Release controlada, sem mesclar na `main` até aprovação.

## 7. Critérios de aceite

- Instalação e inicialização em Windows 10/11 e Windows Server suportados, sem WSL ou VM.
- Banco e backend iniciam sem Docker.
- Atalho inicia os serviços necessários e abre a interface.
- Ferramentas incompatíveis não aparecem como disponíveis.
- Execução de tarefas fica confinada ao workspace e ao Job Object; cancelamento elimina descendentes.
- Limites de memória/processos/tempo funcionam e são testados.
- Interface e relatórios em português do Brasil e identidade DEFINITECH.
- Varreduras respeitam o escopo autorizado.
- Nenhuma correção é aplicada sem aprovação explícita; ações ficam registradas.
- Nenhuma funcionalidade de administração remota por WinRM/SSH.
- Instalador não instala drivers ou dependências não licenciadas sem consentimento.
- `main` permanece intacta até aprovação.

## 8. Referências técnicas

- [ARTEX upstream](https://github.com/RuoJi6/ARTEX)
- [FailSafe ARTEX](https://github.com/failsafe-security/artex)
- [EDB — parâmetros de instalação PostgreSQL no Windows](https://www.enterprisedb.com/docs/supported-open-source/postgresql/installing/command_line_parameters/)
- [EDB — instalação PostgreSQL no Windows](https://www.enterprisedb.com/docs/supported-open-source/postgresql/installing/windows/)
- [Npcap OEM — licença de redistribuição](https://npcap.com/oem/redist)
- [Npcap — projeto e termos para usuários finais](https://github.com/nmap/npcap)
- [Microsoft — Job Objects](https://learn.microsoft.com/en-us/windows/win32/procthread/job-objects)
- [Microsoft — limites de memória de Job Objects](https://learn.microsoft.com/en-us/windows/win32/api/winnt/ns-winnt-jobobject_extended_limit_information)
- [Microsoft — conta LocalService](https://learn.microsoft.com/en-us/windows/win32/services/localservice-account)

---
**Nota:** este documento define a arquitetura proposta. Não representa uma alegação de que o aplicativo Windows já foi implementado, testado ou está pronto para distribuição.
