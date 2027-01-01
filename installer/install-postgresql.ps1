[CmdletBinding()]
param(
    [string]$ProgramDataRoot = (Join-Path $env:ProgramData 'DEFINITECH\Network Security'),
    [string]$SkillDir = (Join-Path $env:ProgramFiles 'DEFINITECH\Network Security\skills'),
    [string]$InstallPrefix = '',
    [string]$DataDirectory = ''
)
$ErrorActionPreference = 'Stop'
$ServiceName = 'DEFINITECHPostgreSQL'
$Port = 55432
$AppRole = 'definitech_ns'
$AppDatabase = 'definitech_ns'
$BootstrapFile = Join-Path $ProgramDataRoot 'postgres-bootstrap.json'
$ConfigFile = Join-Path $ProgramDataRoot 'config.json'
$ProgressLog = Join-Path $ProgramDataRoot 'postgres-install.log'
$DiagnosticLog = Join-Path $env:TEMP 'DEFINITECH-PostgreSQL\bootstrap.log'

function Write-ProgressLog([string]$Message) {
    $line = "$(Get-Date -Format o) $Message"
    try {
        Add-Content -LiteralPath $ProgressLog -Value $line -Encoding UTF8
    } catch {
        [Console]::Error.WriteLine("ProgramData log write failed: $($_.Exception.Message)")
    }
    try {
        $diagnosticDirectory = Split-Path -Parent $DiagnosticLog
        New-Item -ItemType Directory -Force -Path $diagnosticDirectory | Out-Null
        Add-Content -LiteralPath $DiagnosticLog -Value $line -Encoding UTF8
    } catch {
        [Console]::Error.WriteLine("Diagnostic log write failed: $($_.Exception.Message)")
    }
    Write-Output $line
}

function New-RandomSecret {
    $bytes = New-Object byte[] 32
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    return ([BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant() + 'A!9z')
}
function Get-Sha256Hex([string]$Path) {
    $algorithm = [System.Security.Cryptography.SHA256]::Create()
    $stream = $null
    try {
        $stream = [System.IO.File]::OpenRead($Path)
        $hash = $algorithm.ComputeHash($stream)
        return [BitConverter]::ToString($hash).Replace('-', '').ToLowerInvariant()
    } finally {
        if ($null -ne $stream) { $stream.Dispose() }
        $algorithm.Dispose()
    }
}

function Set-AdminOnlyDirectoryAcl([string]$Path) {
    & icacls.exe $Path /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' /T /C | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "Não foi possível restringir o diretório de provisionamento: $Path" }
}
function Set-RestrictedFileAcl([string]$Path) {
    & icacls.exe $Path /inheritance:r /grant:r '*S-1-5-18:F' '*S-1-5-32-544:F' /C | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "Não foi possível proteger o arquivo de segredos: $Path" }
}
function Set-AppDataAcl([string]$Path) {
    & icacls.exe $Path /inheritance:r /grant:r '*S-1-5-19:(OI)(CI)M' '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' /T /C | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "Não foi possível proteger os dados do DEFINITECH: $Path" }
}
function Invoke-Psql([string]$PsqlPath, [string]$Sql, [string]$SuperPassword, [switch]$Capture) {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $PsqlPath
    $psi.Arguments = "-X -q -t -A -v ON_ERROR_STOP=1 -h 127.0.0.1 -p $Port -U postgres -d postgres"
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardInput = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.EnvironmentVariables['PGPASSWORD'] = $SuperPassword
    $process = New-Object System.Diagnostics.Process
    $process.StartInfo = $psi
    if (-not $process.Start()) { throw 'Não foi possível iniciar o cliente PostgreSQL.' }
    $process.StandardInput.WriteLine($Sql)
    $process.StandardInput.Close()
    $stdout = $process.StandardOutput.ReadToEnd()
    $stderr = $process.StandardError.ReadToEnd()
    $process.WaitForExit()
    if ($process.ExitCode -ne 0) { throw "Falha ao preparar o banco PostgreSQL (código $($process.ExitCode)): $stderr" }
    if ($Capture) { return $stdout.Trim() }
    return $null
}
function Test-AppDatabase([string]$PsqlPath, $DatabaseConfig) {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $PsqlPath
    $psi.Arguments = '-X -q -v ON_ERROR_STOP=1 -h 127.0.0.1 -p ' + $DatabaseConfig.port + ' -U ' + $DatabaseConfig.user + ' -d ' + $DatabaseConfig.dbname + ' -c "SELECT 1;"'
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.EnvironmentVariables['PGPASSWORD'] = $DatabaseConfig.password
    $process = New-Object System.Diagnostics.Process
    $process.StartInfo = $psi
    if (-not $process.Start()) { throw 'Não foi possível validar a conexão do aplicativo com PostgreSQL.' }
    $stdout = $process.StandardOutput.ReadToEnd()
    $stderr = $process.StandardError.ReadToEnd()
    $process.WaitForExit()
    if ($process.ExitCode -ne 0) { throw "A conexão do aplicativo com PostgreSQL falhou: $stderr" }
}
function Wait-Postgres([string]$PgBin) {
    $ready = Join-Path $PgBin 'pg_isready.exe'
    for ($i = 0; $i -lt 90; $i++) {
        & $ready -h 127.0.0.1 -p $Port -t 2 | Out-Null
        if ($LASTEXITCODE -eq 0) { return }
        Start-Sleep -Seconds 2
    }
    throw "O serviço PostgreSQL $ServiceName não ficou pronto na porta $Port."
}
function Get-PostgresMajor {
    $os = Get-CimInstance Win32_OperatingSystem
    $build = [int]$os.BuildNumber
    $productType = [int]$os.ProductType
    if ($productType -eq 1 -and $build -lt 16299) { throw 'Este instalador exige Windows 10 build 16299 ou superior.' }
    if ($productType -ne 1 -and $build -lt 14393) { throw 'Windows Server anterior a 2016 não é suportado.' }
    if ($productType -ne 1 -and $build -lt 17763) { return 15 }
    if ($productType -ne 1 -and $build -ge 26100) { return 18 }
    return 17
}

try {
    if (-not ([Security.Principal.WindowsPrincipal] [Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw 'A instalação do PostgreSQL exige privilégios administrativos.'
    }
    New-Item -ItemType Directory -Force -Path $ProgramDataRoot | Out-Null
    Write-ProgressLog 'Preparando integração PostgreSQL...'
    $major = Get-PostgresMajor
    if ([string]::IsNullOrWhiteSpace($InstallPrefix)) {
        $programFiles64 = [Environment]::GetEnvironmentVariable('ProgramW6432')
        if ([string]::IsNullOrWhiteSpace($programFiles64)) { $programFiles64 = $env:ProgramFiles }
        $InstallPrefix = Join-Path $programFiles64 "DEFINITECH\PostgreSQL\$major"
    }
    if ([string]::IsNullOrWhiteSpace($DataDirectory)) { $DataDirectory = Join-Path $env:ProgramData "DEFINITECH\PostgreSQL\$major\data" }
    $serviceName = "$ServiceName$major"
    $service = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
    $serviceInfo = Get-CimInstance Win32_Service -Filter "Name='$serviceName'" -ErrorAction SilentlyContinue
    if ($serviceInfo -and $serviceInfo.PathName -notlike "*$InstallPrefix*") {
        throw "O serviço $serviceName já existe, mas não pertence à instalação DEFINITECH. Nenhuma alteração foi feita."
    }
    if (Test-Path $ConfigFile) {
        if (-not $serviceInfo) { throw 'A configuração existe, mas o serviço PostgreSQL dedicado está ausente. Os dados foram preservados; reparo manual necessário.' }
        if ($service.Status -ne 'Running') { Start-Service -Name $serviceName }
        $pgBin = Join-Path $InstallPrefix 'bin'
        Wait-Postgres $pgBin
        $existingConfig = Get-Content $ConfigFile -Raw | ConvertFrom-Json
        Test-AppDatabase (Join-Path $pgBin 'psql.exe') $existingConfig.database
        Set-AppDataAcl $ProgramDataRoot
        Remove-Item -LiteralPath $BootstrapFile -Force -ErrorAction SilentlyContinue
        Write-Output "PostgreSQL $major já configurado; serviço, banco e credenciais validados sem alterações."
        exit 0
    }
    Set-AdminOnlyDirectoryAcl $ProgramDataRoot
    if ($serviceInfo) {
        if (-not (Test-Path $BootstrapFile)) { throw 'O serviço PostgreSQL dedicado existe sem configuração nem credenciais de provisionamento. Nenhum banco foi alterado.' }
        $bootstrap = Get-Content $BootstrapFile -Raw | ConvertFrom-Json
    } else {
        if ((Test-Path $InstallPrefix) -or (Test-Path $DataDirectory)) {
            throw "Foram encontrados arquivos PostgreSQL em $InstallPrefix ou $DataDirectory, mas o serviço não existe. Para proteger dados preexistentes, a instalação foi interrompida."
        }
        $listener = Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue
        if ($listener) { throw "A porta local $Port já está ocupada. Nenhum serviço existente será modificado." }
        $existingAccount = Get-CimInstance Win32_UserAccount -Filter "LocalAccount=True AND Name='DEFINITECHPostgres'" -ErrorAction SilentlyContinue
        if ($existingAccount) { throw 'A conta local DEFINITECHPostgres já existe. Por segurança, a instalação automática foi interrompida.' }
        if ($major -eq 18) {
            $version = '18.7-4'
            $installerName = 'postgresql-18.7-4-windows-x64.exe'
            $sha256 = '876970dc052a2d519510d746ad71f48950257f9311ee7884b85b5002e890b714'
        } elseif ($major -eq 17) {
            $version = '17.12-4'
            $installerName = 'postgresql-17.12-4-windows-x64.exe'
            $sha256 = '26f260324a9e78330f8d7b2d5cac2e2aab32c6662cf38a9f11bb78f1e20315e2'
        } else {
            $version = '15.20-4'
            $installerName = 'postgresql-15.20-4-windows-x64.exe'
            $sha256 = '5fd5148d68b9def4c7dbf3b26da326a20cbec3fdbd25aba7ebfe4c26ded258f4'
        }
        $bootstrap = [ordered]@{
            major = $major
            superPassword = New-RandomSecret
            servicePassword = New-RandomSecret
            appPassword = New-RandomSecret
        }
        $bootstrap | ConvertTo-Json | Set-Content -LiteralPath $BootstrapFile -Encoding ASCII
        Set-RestrictedFileAcl $BootstrapFile
        $downloadDir = Join-Path $env:TEMP 'DEFINITECH-PostgreSQL'
        New-Item -ItemType Directory -Force -Path $downloadDir | Out-Null
        $installerPath = Join-Path $downloadDir $installerName
        $downloadUrl = "https://get.enterprisedb.com/postgresql/$installerName"
        Write-ProgressLog "Baixando PostgreSQL $version do repositório oficial EDB..."
        [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
        Write-ProgressLog 'Download iniciado; timeout máximo de 5 minutos.'
        Invoke-WebRequest -Uri $downloadUrl -OutFile $installerPath -UseBasicParsing -TimeoutSec 300
        Write-ProgressLog "Download concluído: $((Get-Item -LiteralPath $installerPath).Length) bytes."
        $actualHash = Get-Sha256Hex $installerPath
        if ($actualHash -ne $sha256) { throw "O SHA-256 do instalador PostgreSQL não confere. Esperado: $sha256; recebido: $actualHash." }
        # O SHA-256 fixado por versão valida integralmente o binário oficial da EDB.
        # Não depender de Microsoft.PowerShell.Security evita falha de carregamento no host Windows PowerShell do NSIS.
        Write-ProgressLog 'Integridade do instalador PostgreSQL confirmada pelo SHA-256 fixado.'
        $optionFile = Join-Path $downloadDir 'postgresql-options.ini'
        $options = @(
            'mode=unattended',
            'unattendedmodeui=none',
            "prefix=$InstallPrefix",
            "datadir=$DataDirectory",
            "serverport=$Port",
            "servicename=$serviceName",
            'serviceaccount=DEFINITECHPostgres',
            "servicepassword=$($bootstrap.servicePassword)",
            'superaccount=postgres',
            "superpassword=$($bootstrap.superPassword)",
            'disable-components=pgAdmin,stackbuilder',
            'enable_acledit=1',
            'create_shortcuts=0',
            'install_runtimes=1'
        )
        $options | Set-Content -LiteralPath $optionFile -Encoding ASCII
        try {
            Set-RestrictedFileAcl $optionFile
            Write-ProgressLog "Instalando serviço PostgreSQL $serviceName..."
            $argumentLine = '--optionfile "' + $optionFile + '" --mode unattended --unattendedmodeui none'
            $process = Start-Process -FilePath $installerPath -ArgumentList $argumentLine -PassThru -NoNewWindow
            Write-ProgressLog "Instalador EDB iniciado (PID $($process.Id)); aguardando até 12 minutos..."
            $waited = $process.WaitForExit(720000)
            if (-not $waited) {
                & taskkill.exe /PID $process.Id /T /F | Out-Null
                Write-ProgressLog 'O instalador EDB excedeu o limite de 12 minutos e foi encerrado.'
                throw 'O instalador EDB excedeu o limite de 12 minutos e foi encerrado.'
            }
            $process.Refresh()
            if (-not $process.HasExited) {
                throw "Não foi possível confirmar o encerramento do instalador EDB (PID $($process.Id))."
            }
            $edbExitCode = $process.ExitCode
            if ($null -eq $edbExitCode) {
                # Start-Process may lose the exit code when the EDB bootstrapper
                # hands off work to its child process. Service and cluster
                # readiness checks below are the authoritative success criteria.
                Write-ProgressLog "O processo EDB terminou sem expor código de saída; validando serviço e cluster diretamente..."
            } elseif ([int]$edbExitCode -ne 0) {
                throw "O instalador EDB terminou com código $edbExitCode."
            } else {
                Write-ProgressLog "Instalador EDB finalizado com código $edbExitCode; validando serviço e cluster..."
            }
        } finally {
            Remove-Item -LiteralPath $optionFile -Force -ErrorAction SilentlyContinue
            Remove-Item -LiteralPath $installerPath -Force -ErrorAction SilentlyContinue
            # Preserve bootstrap.log in the temporary directory for CI diagnostics and support.
        }
        $service = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
        if (-not $service) { throw "O instalador EDB terminou, mas o serviço $serviceName não foi criado." }
    }
    if ($bootstrap.major -ne $major) { throw 'A versão PostgreSQL registrada para recuperação não corresponde ao sistema atual.' }
    if (-not (Test-Path (Join-Path $InstallPrefix 'bin\psql.exe'))) { throw 'O cliente psql não foi encontrado na instalação PostgreSQL dedicada.' }
    $pgBin = Join-Path $InstallPrefix 'bin'
    $service = Get-Service -Name $serviceName
    if ($service.Status -ne 'Running') { Start-Service -Name $serviceName }
    Write-ProgressLog 'Aguardando PostgreSQL ficar disponível...'
    Wait-Postgres $pgBin
    $postgresConfig = Join-Path $DataDirectory 'postgresql.conf'
    if (-not (Test-Path $postgresConfig)) { throw "Arquivo de configuração PostgreSQL não encontrado: $postgresConfig" }
    $pgConfigText = Get-Content -LiteralPath $postgresConfig -Raw
    if ($pgConfigText -match '(?m)^\s*#?\s*listen_addresses\s*=') {
        $pgConfigText = [regex]::Replace($pgConfigText, '(?m)^\s*#?\s*listen_addresses\s*=.*$', "listen_addresses = '127.0.0.1'")
    } else {
        $pgConfigText += [Environment]::NewLine + "listen_addresses = '127.0.0.1'" + [Environment]::NewLine
    }
    $utf8NoBom = New-Object -TypeName System.Text.UTF8Encoding -ArgumentList $false
    [System.IO.File]::WriteAllText($postgresConfig, $pgConfigText, $utf8NoBom)
    Restart-Service -Name $serviceName
    Wait-Postgres $pgBin
    Write-ProgressLog 'Configurando usuário e banco exclusivos do DEFINITECH...'
    $psql = Join-Path $pgBin 'psql.exe'
    $roleExists = Invoke-Psql $psql "SELECT 1 FROM pg_roles WHERE rolname = '$AppRole';" $bootstrap.superPassword -Capture
    if ($roleExists -eq '1') {
        Invoke-Psql $psql "ALTER ROLE $AppRole WITH LOGIN PASSWORD '$($bootstrap.appPassword)';" $bootstrap.superPassword
    } else {
        Invoke-Psql $psql "CREATE ROLE $AppRole LOGIN PASSWORD '$($bootstrap.appPassword)';" $bootstrap.superPassword
    }
    $databaseOwner = Invoke-Psql $psql "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = '$AppDatabase';" $bootstrap.superPassword -Capture
    if ([string]::IsNullOrWhiteSpace($databaseOwner)) {
        Invoke-Psql $psql "CREATE DATABASE $AppDatabase OWNER $AppRole TEMPLATE template0 ENCODING 'UTF8';" $bootstrap.superPassword
    } elseif ($databaseOwner -ne $AppRole) {
        throw "O banco $AppDatabase já existe, mas pertence a '$databaseOwner'. Nenhuma alteração destrutiva foi executada."
    }
    $config = [ordered]@{
        database = [ordered]@{
            host = '127.0.0.1'
            port = $Port
            user = $AppRole
            password = $bootstrap.appPassword
            dbname = $AppDatabase
            sslmode = 'disable'
        }
        skill_dir = $SkillDir
    }
    $configTemp = "$ConfigFile.tmp"
    $json = $config | ConvertTo-Json -Depth 5
    [System.IO.File]::WriteAllText($configTemp, $json, $utf8NoBom)
    Move-Item -LiteralPath $configTemp -Destination $ConfigFile -Force
    Test-AppDatabase $psql $config.database
    New-Item -ItemType Directory -Force -Path (Join-Path $ProgramDataRoot 'data'), (Join-Path $ProgramDataRoot 'logs') | Out-Null
    Set-AppDataAcl $ProgramDataRoot
    Remove-Item -LiteralPath $BootstrapFile -Force -ErrorAction SilentlyContinue
    Write-ProgressLog "PostgreSQL $major instalado e validado. Banco $AppDatabase preparado; escuta limitada a 127.0.0.1:$Port."
    exit 0
}
catch {
    $failure = "Falha na integração PostgreSQL: $($_.Exception.Message)"
    try { Write-ProgressLog $failure } catch { [Console]::Error.WriteLine($failure) }
    exit 1
}
