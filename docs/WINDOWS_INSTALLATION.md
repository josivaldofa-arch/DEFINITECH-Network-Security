# Instalação nativa no Windows

## Requisitos

- Windows 10 build 16299 ou superior, Windows 11, Windows Server 2016, 2019, 2022 ou 2025.
- Windows x64 e privilégios administrativos durante a instalação.
- Conexão HTTPS com os servidores oficiais da EnterpriseDB durante a primeira instalação.
- Espaço livre suficiente para o PostgreSQL (o instalador é baixado durante o setup).

O PostgreSQL é uma dependência obrigatória e é instalado automaticamente. Não é necessário instalar ou configurar PostgreSQL manualmente.

## PostgreSQL provisionado pelo instalador

O setup usa o instalador oficial da EnterpriseDB, valida o SHA-256 fixado no código e exige assinatura Authenticode válida da EnterpriseDB antes de executá-lo.

| Sistema | Versão PostgreSQL | Serviço dedicado |
|---|---:|---|
| Windows Server 2025 | 18.7-4 | `DEFINITECHPostgreSQL18` |
| Windows 10/11 e Windows Server 2019/2022 | 17.12-4 | `DEFINITECHPostgreSQL17` |
| Windows Server 2016 | 15.20-4 | `DEFINITECHPostgreSQL15` |

A instância é isolada das instalações PostgreSQL de outros programas:

- Diretórios de programa: `%ProgramFiles%\DEFINITECH\PostgreSQL\<versão>\`.
- Dados: `%ProgramData%\DEFINITECH\PostgreSQL\<versão>\data\`.
- Porta dedicada: `55432`.
- Escuta limitada a `127.0.0.1`; nenhuma porta PostgreSQL é aberta na rede.
- Conta de serviço Windows dedicada: `DEFINITECHPostgres`.
- Usuário e banco exclusivos da aplicação: `definitech_ns`.
- pgAdmin e StackBuilder não são instalados.

Senhas fortes e aleatórias são geradas durante a instalação. A senha do superusuário PostgreSQL e a senha da conta de serviço são usadas apenas no provisionamento e não ficam no arquivo de configuração da aplicação. A senha do usuário da aplicação fica em `config.json`, protegido por ACL para a conta LocalService, SYSTEM e Administradores.

Se a porta 55432, a conta local dedicada, os diretórios ou o nome do serviço já estiverem ocupados por algo que não seja uma instalação DEFINITECH reconhecida, o setup interrompe a operação sem alterar esses recursos.

## Componentes instalados

- Executável do serviço em `%ProgramFiles%\DEFINITECH\Network Security\artex.exe`.
- Launcher em `%ProgramFiles%\DEFINITECH\Network Security\definitech-launcher.exe`.
- Skills em `%ProgramFiles%\DEFINITECH\Network Security\skills\`.
- Configuração, logs e dados de aplicação em `%ProgramData%\DEFINITECH\Network Security\`.
- Serviço `DEFINITECHNetworkSecurity`, executado como `NT AUTHORITY\LocalService`.
- Dependência do serviço ARTEX em relação ao serviço PostgreSQL dedicado.
- Interface HTTP vinculada exclusivamente a `127.0.0.1:8787`.

O serviço da aplicação não recebe a senha do superusuário do banco. Ele conecta usando apenas o usuário PostgreSQL restrito à base própria.

## Instalação e reparo

1. Execute o instalador DEFINITECH como administrador.
2. Mantenha a conexão com a internet durante o download e a verificação do PostgreSQL.
3. Aguarde a instalação silenciosa do PostgreSQL e a criação do banco e usuário da aplicação.
4. O instalador registra e inicia o serviço DEFINITECH.
5. Abra **DEFINITECH → Network Security** no Menu Iniciar.

Executar novamente o instalador sobre uma instalação existente é o fluxo de reparo/atualização. O provisionador valida a instância dedicada, inicia o serviço PostgreSQL se estiver parado e testa a conexão do usuário da aplicação. Não reinstala, não troca senhas e não sobrescreve o banco existente.

## Atualização, rollback e desinstalação

- A atualização do aplicativo é feita por uma nova versão do instalador; a atualização binária interna do ARTEX é desabilitada no Windows.
- O PostgreSQL não é atualizado automaticamente durante o reparo do aplicativo.
- Para rollback, execute o instalador da versão anterior. A compatibilidade do esquema PostgreSQL entre versões precisa ser verificada antes de reverter.
- A desinstalação remove o serviço, os atalhos e os binários do aplicativo.
- Por segurança dos dados, o serviço PostgreSQL dedicado é parado e configurado para inicialização manual, mas o mecanismo, o banco e os diretórios de dados são preservados. Isso permite reinstalar o aplicativo sem perder os dados.
- `%ProgramData%\DEFINITECH\Network Security\` também é preservado. A remoção definitiva do PostgreSQL e dos dados deve ser feita separadamente, após backup administrativo.

## Limitações da primeira distribuição

- A primeira instalação exige internet para baixar o instalador PostgreSQL oficial da EDB.
- O instalador do DEFINITECH ainda não possui assinatura Authenticode própria.
- O gateway transparente e os recursos que dependem de TUN/iptables/Docker no upstream não são ativados no Windows.
- O launcher só abre a interface local; não expõe o serviço à rede.
