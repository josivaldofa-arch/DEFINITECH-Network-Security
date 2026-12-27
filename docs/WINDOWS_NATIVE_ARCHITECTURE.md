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
- O instalador deverá instalar/configurar uma instância local do PostgreSQL como serviço Windows, ou detectar uma instância local compatível já instalada.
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
