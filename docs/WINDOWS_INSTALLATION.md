# Instalação nativa no Windows

## Requisitos

- Windows 10/11 x64 ou Windows Server x64.
- PostgreSQL local já instalado e iniciado.
- Uma base de dados e um usuário PostgreSQL dedicados ao ARTEX.
- Acesso administrativo durante a instalação.

O ARTEX usa PostgreSQL como banco de dados obrigatório. O instalador não instala nem reconfigura uma instância PostgreSQL existente. Informe uma connection string válida na etapa de instalação, por exemplo:

```text
postgres://artex:senha-url-encoded@127.0.0.1:5432/artex?sslmode=disable
```

Caracteres especiais na senha devem ser codificados para URL. A conta e a base precisam existir e permitir que o serviço crie/atualize o esquema.

## Componentes instalados

- Executável do serviço em `%ProgramFiles%\DEFINITECH\Network Security\artex.exe`.
- Launcher em `%ProgramFiles%\DEFINITECH\Network Security\definitech-launcher.exe`.
- Configuração e dados em `%ProgramData%\DEFINITECH\Network Security\`.
- Serviço `DEFINITECHNetworkSecurity`, executado como `NT AUTHORITY\LocalService`.
- Interface HTTP vinculada exclusivamente a `127.0.0.1:8787`.

O serviço recebe permissão de modificação apenas no diretório de dados em ProgramData. Usuários locais recebem apenas consulta e permissão para iniciar o serviço. O binário instalado em Program Files não é gravável pela conta do serviço.

## Instalação e reparo

1. Instale e inicie o PostgreSQL local.
2. Crie a base e o usuário dedicados ao ARTEX.
3. Execute o instalador NSIS como administrador.
4. Informe a connection string PostgreSQL na etapa solicitada.
5. Abra **DEFINITECH → Network Security** no Menu Iniciar.
6. Na primeira abertura, configure a senha administrativa na interface.

Executar novamente o instalador sobre uma instalação existente é o fluxo de reparo/atualização: o serviço é parado e recriado, os binários são substituídos e os dados/configuração existentes são preservados. A connection string existente não é sobrescrita durante o reparo.

## Atualização, rollback e desinstalação

- A atualização do Windows é feita por uma nova versão do instalador; a atualização binária interna do ARTEX é desabilitada.
- Para rollback, execute o instalador da versão anterior. A compatibilidade do esquema PostgreSQL entre versões precisa ser verificada antes de reverter.
- A desinstalação remove o serviço, os atalhos e os binários em Program Files.
- O diretório ProgramData é preservado, incluindo configuração, banco/artefatos e chave JWT. A remoção desses dados deve ser uma ação administrativa separada.

## Limitações da primeira distribuição

- PostgreSQL não é empacotado pelo instalador nesta etapa.
- O instalador ainda não é assinado com certificado Authenticode.
- O gateway transparente e os recursos que dependem de TUN/iptables/Docker no upstream não são ativados no Windows.
- O launcher só abre a interface local; não expõe o serviço à rede.
