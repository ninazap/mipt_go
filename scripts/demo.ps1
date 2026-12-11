<#
.SYNOPSIS
    Сквозной демо-сценарий HTTP API «Система аналитики личных трат».

.DESCRIPTION
    Проверяет полный путь: ping -> регистрация -> логин (JWT) -> бюджет ->
    транзакции (включая 409 при превышении бюджета) -> импорт CSV ->
    отчёт (и повторный отчёт из кэша Redis) -> экспорт CSV.

    Требования: запущенный стек (docker compose up --build -d) и curl.exe
    (входит в Windows 10/11). Скрипт совместим с Windows PowerShell 5.1.

.PARAMETER BaseUrl
    Адрес Gateway. По умолчанию http://localhost:8080.

.PARAMETER TimeoutSec
    Таймаут одного HTTP-запроса в секундах. По умолчанию 15.

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File scripts/demo.ps1

.EXAMPLE
    powershell -NoProfile -ExecutionPolicy Bypass -File scripts/demo.ps1 -BaseUrl http://localhost:8080
#>
[CmdletBinding()]
param(
    [string]$BaseUrl = 'http://localhost:8080',
    [int]$TimeoutSec = 15
)

$ErrorActionPreference = 'Stop'
$script:BaseUrl = $BaseUrl.TrimEnd('/')
$script:Results = New-Object System.Collections.ArrayList
$script:TempDir = Join-Path $env:TEMP ('cashapp-demo-' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
$script:Token = $null
$script:DateFrom = '2026-10-01'
$script:DateTo = '2026-10-31'
$script:Stamp = $null
$script:Email = $null
$script:Category = $null
$script:BudgetLimit = 5000

New-Item -ItemType Directory -Path $script:TempDir -Force | Out-Null

function Add-Result {
    param([string]$Step, [string]$Expected, [string]$Actual, [bool]$Ok)
    [void]$script:Results.Add([pscustomobject]@{
        Step     = $Step
        Expected = $Expected
        Actual   = $Actual
        Result   = $(if ($Ok) { 'OK' } else { 'FAIL' })
    })
}

function Write-Section {
    param([string]$Title)
    Write-Host ''
    Write-Host ('=== ' + $Title + ' ===') -ForegroundColor Cyan
}

function Get-Preview {
    param([string]$Text, [int]$MaxLength = 200)
    if ([string]::IsNullOrWhiteSpace($Text)) { return '' }
    $oneLine = ($Text -replace '\s+', ' ').Trim()
    if ($oneLine.Length -le $MaxLength) { return $oneLine }
    return $oneLine.Substring(0, $MaxLength) + '...'
}

function Get-TokenPreview {
    param([string]$Token)
    if ([string]::IsNullOrEmpty($Token)) { return '<нет>' }
    if ($Token.Length -le 24) { return $Token }
    return $Token.Substring(0, 24) + '...'
}

function ConvertFrom-JsonSafe {
    param([string]$Text)
    if ([string]::IsNullOrWhiteSpace($Text)) { return $null }
    try { return ($Text | ConvertFrom-Json) } catch { return $null }
}

function Write-BodyFile {
    param([string]$Name, $Payload)
    $path = Join-Path $script:TempDir $Name
    $json = $Payload | ConvertTo-Json -Compress -Depth 5
    [System.IO.File]::WriteAllText($path, $json, (New-Object System.Text.UTF8Encoding($false)))
    return $path
}

function Invoke-Curl {
    param([string[]]$CurlArgs)
    $outFile = Join-Path $script:TempDir ([guid]::NewGuid().ToString('N') + '.out')
    $headerFile = Join-Path $script:TempDir ([guid]::NewGuid().ToString('N') + '.hdr')
    $allArgs = @('-s', '-S', '--max-time', [string]$TimeoutSec,
                 '-o', $outFile, '-D', $headerFile, '-w', '%{http_code}') + $CurlArgs

    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $output = & curl.exe @allArgs 2>&1
    } finally {
        $ErrorActionPreference = $previous
    }

    $code = 0
    if ($null -ne $output) {
        $text = (($output | ForEach-Object { $_.ToString() }) -join ' ').Trim()
        if ($text -match '(\d{3})$') { $code = [int]$Matches[1] }
    }

    $body = ''
    if (Test-Path -LiteralPath $outFile) {
        $body = [System.IO.File]::ReadAllText($outFile)
        Remove-Item -LiteralPath $outFile -Force -ErrorAction SilentlyContinue
    }
    $headers = ''
    if (Test-Path -LiteralPath $headerFile) {
        $headers = [System.IO.File]::ReadAllText($headerFile)
        Remove-Item -LiteralPath $headerFile -Force -ErrorAction SilentlyContinue
    }
    return [pscustomobject]@{ Code = $code; Body = $body; Headers = $headers }
}

function Invoke-Api {
    param(
        [Parameter(Mandatory = $true)][string]$Method,
        [Parameter(Mandatory = $true)][string]$Path,
        [string]$Token,
        [string]$BodyFile,
        [string]$ContentType = 'application/json'
    )
    $curlArgs = @('-X', $Method)
    if (-not [string]::IsNullOrEmpty($Token)) {
        $curlArgs += @('-H', "Authorization: Bearer $Token")
    }
    if (-not [string]::IsNullOrEmpty($BodyFile)) {
        $curlArgs += @('-H', "Content-Type: $ContentType", '--data-binary', "@$BodyFile")
    }
    $curlArgs += @($script:BaseUrl + $Path)
    return Invoke-Curl -CurlArgs $curlArgs
}

function Step-Ping {
    Write-Section 'Шаг 1. GET /ping - Gateway запущен'
    $response = Invoke-Api -Method 'GET' -Path '/ping'
    $payload = ConvertFrom-JsonSafe $response.Body
    $ok = ($response.Code -eq 200 -and $null -ne $payload -and $payload.status -eq 'ok')
    Add-Result 'GET /ping' '200, {"status":"ok"}' ("HTTP {0}, {1}" -f $response.Code, (Get-Preview $response.Body)) $ok
    if (-not $ok) {
        throw 'Gateway недоступен. Поднимите стек: docker compose up --build -d'
    }
}

function Step-Register {
    $script:Stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $script:Email = 'demo-' + $script:Stamp + '@example.com'
    $script:Password = 'secret123'
    Write-Section ('Шаг 2. POST /api/auth/register - регистрация ' + $script:Email)
    $bodyFile = Write-BodyFile 'register.json' ([ordered]@{ email = $script:Email; password = $script:Password })
    $response = Invoke-Api -Method 'POST' -Path '/api/auth/register' -BodyFile $bodyFile
    $payload = ConvertFrom-JsonSafe $response.Body
    $ok = ($response.Code -eq 201 -and $null -ne $payload -and $payload.user_id -gt 0 -and $payload.email -eq $script:Email)
    Add-Result 'POST /api/auth/register' '201, user_id > 0, email' ("HTTP {0}, {1}" -f $response.Code, (Get-Preview $response.Body)) $ok
    if (-not $ok) { throw 'Регистрация не удалась' }
}

function Step-Login {
    Write-Section 'Шаг 3. POST /api/auth/login - получение JWT'
    $bodyFile = Write-BodyFile 'login.json' ([ordered]@{ email = $script:Email; password = $script:Password })
    $response = Invoke-Api -Method 'POST' -Path '/api/auth/login' -BodyFile $bodyFile
    $payload = ConvertFrom-JsonSafe $response.Body
    $expiresAt = ''
    if ($null -ne $payload) { $expiresAt = [string]$payload.expires_at }
    $ok = ($response.Code -eq 200 -and $null -ne $payload -and -not [string]::IsNullOrEmpty($payload.token))
    if ($ok) { $script:Token = [string]$payload.token }
    $actual = "HTTP {0}, token={1}, expires_at={2}" -f $response.Code, (Get-TokenPreview $script:Token), $expiresAt
    Add-Result 'POST /api/auth/login' '200, token и expires_at' $actual $ok
    if (-not $ok) { throw 'Логин не удался' }
}

function Step-Budget {
    $script:Category = 'Food-' + $script:Stamp
    Write-Section ('Шаг 4. POST /api/budgets - бюджет 5000 для категории ' + $script:Category)
    $body = [ordered]@{ category = $script:Category; limit = $script:BudgetLimit; period = 'month' }
    $bodyFile = Write-BodyFile 'budget.json' $body
    $response = Invoke-Api -Method 'POST' -Path '/api/budgets' -Token $script:Token -BodyFile $bodyFile
    $payload = ConvertFrom-JsonSafe $response.Body
    $ok = ($response.Code -eq 201 -and $null -ne $payload -and $payload.category -eq $script:Category)
    Add-Result 'POST /api/budgets' '201, бюджет сохранён' ("HTTP {0}, {1}" -f $response.Code, (Get-Preview $response.Body)) $ok
    if (-not $ok) { throw 'Не удалось сохранить бюджет' }
}

function Step-Transaction {
    Write-Section 'Шаг 5. POST /api/transactions - расход 1000 (в пределах бюджета)'
    $body = [ordered]@{ amount = 1000; category = $script:Category; description = 'Обед'; date = '2026-10-05' }
    $bodyFile = Write-BodyFile 'transaction-ok.json' $body
    $response = Invoke-Api -Method 'POST' -Path '/api/transactions' -Token $script:Token -BodyFile $bodyFile
    $payload = ConvertFrom-JsonSafe $response.Body
    $ok = ($response.Code -eq 201 -and $null -ne $payload -and $payload.id -gt 0)
    Add-Result 'POST /api/transactions' '201, транзакция с id' ("HTTP {0}, {1}" -f $response.Code, (Get-Preview $response.Body)) $ok
    if (-not $ok) { throw 'Не удалось добавить транзакцию' }
}

function Step-BudgetExceeded {
    Write-Section 'Шаг 6. POST /api/transactions - расход 4500, превышение бюджета'
    $body = [ordered]@{ amount = 4500; category = $script:Category; description = 'Крупная покупка'; date = '2026-10-06' }
    $bodyFile = Write-BodyFile 'transaction-exceeded.json' $body
    $response = Invoke-Api -Method 'POST' -Path '/api/transactions' -Token $script:Token -BodyFile $bodyFile
    $ok = ($response.Code -eq 409 -and $response.Body -match 'budget exceeded')
    Add-Result 'POST /api/transactions (превышение)' '409, {"error":"budget exceeded"}' ("HTTP {0}, {1}" -f $response.Code, (Get-Preview $response.Body)) $ok
}

function Step-Import {
    Write-Section 'Шаг 7. POST /api/transactions/import - импорт CSV (4 валидных + 1 ошибочная строка)'
    $transport = 'Transport-' + $script:Stamp
    $entertainment = 'Entertainment-' + $script:Stamp
    $csvPath = Join-Path $script:TempDir 'transactions.csv'
    $csvLines = @(
        'date,amount,category,description',
        ('2026-10-07,300,' + $transport + ',Метро'),
        ('2026-10-08,1200,' + $entertainment + ',Кино'),
        ('2026-10-09,250,' + $script:Category + ',Кофе'),
        ('2026-10-10,800,' + $transport + ',Такси'),
        ('2026-10-11,-50,' + $script:Category + ',Ошибка: отрицательная сумма')
    )
    [System.IO.File]::WriteAllText($csvPath, (($csvLines -join "`r`n") + "`r`n"), (New-Object System.Text.UTF8Encoding($false)))
    $response = Invoke-Curl -CurlArgs @(
        '-X', 'POST',
        ($script:BaseUrl + '/api/transactions/import'),
        '-H', "Authorization: Bearer $($script:Token)",
        '-F', "file=@$csvPath;type=text/csv"
    )
    $payload = ConvertFrom-JsonSafe $response.Body
    $imported = -1
    $failedRows = -1
    $firstErrorLine = -1
    if ($null -ne $payload) {
        $imported = [int]$payload.imported
        $failedRows = [int]$payload.failed
        if ($null -ne $payload.errors) {
            $errorRows = @($payload.errors)
            if ($errorRows.Count -gt 0) { $firstErrorLine = [int]$errorRows[0].line }
        }
    }
    $ok = ($response.Code -eq 200 -and $imported -eq 4 -and $failedRows -eq 1 -and $firstErrorLine -eq 6)
    $actual = "HTTP {0}, imported={1}, failed={2}, первая ошибка line={3}" -f $response.Code, $imported, $failedRows, $firstErrorLine
    Add-Result 'POST /api/transactions/import' '200, imported=4, failed=1, errors[0].line=6' $actual $ok
}

function Step-Report {
    Write-Section ('Шаг 8. GET /api/reports/summary - отчёт за ' + $script:DateFrom + '..' + $script:DateTo)
    $path = '/api/reports/summary?from=' + $script:DateFrom + '&to=' + $script:DateTo
    $response = Invoke-Api -Method 'GET' -Path $path -Token $script:Token
    $payload = ConvertFrom-JsonSafe $response.Body
    $total = -1
    $spent = -1
    $percent = -1
    $usage = $null
    if ($null -ne $payload) {
        $total = [double]$payload.total_amount
        if ($null -ne $payload.budgets) {
            $usage = @($payload.budgets) | Where-Object { $_.category -eq $script:Category } | Select-Object -First 1
        }
    }
    if ($null -ne $usage) {
        $spent = [double]$usage.spent
        $percent = [double]$usage.percent
    }
    $ok = ($response.Code -eq 200 -and $total -gt 0 -and $spent -eq 1250 -and $percent -eq 25)
    $actual = "HTTP {0}, total_amount={1}, {2}: spent={3}, percent={4}" -f $response.Code, $total, $script:Category, $spent, $percent
    if (-not $ok -and $response.Code -eq 200) {
        # На общем стенде в Redis мог остаться отчёт за тот же период (TTL 30 с),
        # посчитанный до появления наших транзакций. Ждём истечения TTL и повторяем.
        Write-Host 'Отчёт не совпал (возможно, устаревший кэш Redis). Жду 31 с и повторяю...' -ForegroundColor Yellow
        Start-Sleep -Seconds 31
        $response = Invoke-Api -Method 'GET' -Path $path -Token $script:Token
        $payload = ConvertFrom-JsonSafe $response.Body
        $total = -1
        $spent = -1
        $percent = -1
        $usage = $null
        if ($null -ne $payload) {
            $total = [double]$payload.total_amount
            if ($null -ne $payload.budgets) {
                $usage = @($payload.budgets) | Where-Object { $_.category -eq $script:Category } | Select-Object -First 1
            }
        }
        if ($null -ne $usage) {
            $spent = [double]$usage.spent
            $percent = [double]$usage.percent
        }
        $ok = ($response.Code -eq 200 -and $total -gt 0 -and $spent -eq 1250 -and $percent -eq 25)
        $actual = "HTTP {0}, total_amount={1}, {2}: spent={3}, percent={4}" -f $response.Code, $total, $script:Category, $spent, $percent
    }
    Add-Result 'GET /api/reports/summary' ('200, total>0, бюджет: spent=1250, percent=25') $actual $ok
}

function Step-ReportCached {
    Write-Section 'Шаг 9. Повторный GET /api/reports/summary - ответ из кэша Redis'
    $path = '/api/reports/summary?from=' + $script:DateFrom + '&to=' + $script:DateTo
    $response = Invoke-Api -Method 'GET' -Path $path -Token $script:Token
    $payload = ConvertFrom-JsonSafe $response.Body
    $ok = ($response.Code -eq 200 -and $null -ne $payload)
    Add-Result 'GET /api/reports/summary (повторно)' '200, тот же период (cache hit в логах Ledger)' ("HTTP {0}, total_amount={1}" -f $response.Code, $(if ($null -ne $payload) { $payload.total_amount } else { '' })) $ok
}

function Step-Export {
    Write-Section 'Шаг 10. GET /api/transactions/export.csv - выгрузка CSV'
    $response = Invoke-Api -Method 'GET' -Path '/api/transactions/export.csv' -Token $script:Token
    $lines = @(($response.Body -split "`r?`n") | Where-Object { $_.Trim() -ne '' })
    $headerOk = ($lines.Count -gt 0 -and $lines[0].Trim() -eq 'id,date,amount,category,description')
    $contentTypeOk = ($response.Headers -match '(?i)content-type:\s*text/csv')
    $rowOk = $false
    if ($lines.Count -gt 1) {
        $rowOk = (@($lines | Where-Object { $_ -match [regex]::Escape($script:Category) }).Count -gt 0)
    }
    $ok = ($response.Code -eq 200 -and $headerOk -and $contentTypeOk -and $rowOk)
    $actual = "HTTP {0}, Content-Type text/csv: {1}, строк: {2}, заголовок: {3}" -f $response.Code, $contentTypeOk, $lines.Count, $headerOk
    Add-Result 'GET /api/transactions/export.csv' '200, text/csv, заголовок id,date,amount,category,description' $actual $ok
}

function Show-Summary {
    Write-Section 'Итоги демо-сценария'
    $table = $script:Results | Format-Table -AutoSize @(
        @{ Label = 'Шаг'; Expression = { $_.Step } },
        @{ Label = 'Ожидание'; Expression = { $_.Expected } },
        @{ Label = 'Получено'; Expression = { $_.Actual } },
        @{ Label = 'Результат'; Expression = { $_.Result } }
    )
    $table | Out-String -Width 240 | Write-Host

    $failed = @($script:Results | Where-Object { $_.Result -ne 'OK' }).Count
    if ($script:Results.Count -eq 0) {
        Write-Host 'ИТОГ: FAIL - проверки не выполнялись' -ForegroundColor Red
        return 1
    }
    if ($failed -gt 0) {
        Write-Host ("ИТОГ: FAIL - не прошло проверок: {0} из {1}" -f $failed, $script:Results.Count) -ForegroundColor Red
        Write-Host ("Ответы сохранены в каталоге: {0}" -f $script:TempDir)
        return 1
    }
    Write-Host ("ИТОГ: OK - все {0} проверок пройдены" -f $script:Results.Count) -ForegroundColor Green
    Write-Host ("Данные прогона: email={0}, категория={1}, период={2}..{3}" -f $script:Email, $script:Category, $script:DateFrom, $script:DateTo)
    Write-Host 'Кэш Redis: docker compose logs ledger | Select-String "Cache hit"'
    Write-Host 'Остановить стек: docker compose down (с данными: down -v)'
    return 0
}

$exitCode = 1
try {
    if (-not (Get-Command 'curl.exe' -ErrorAction SilentlyContinue)) {
        throw 'curl.exe не найден в PATH. Нужен Windows 10/11 или отдельная установка curl.'
    }
    Write-Host ('Демо API: {0}' -f $script:BaseUrl) -ForegroundColor Yellow
    Step-Ping
    Step-Register
    Step-Login
    Step-Budget
    Step-Transaction
    Step-BudgetExceeded
    Step-Import
    Step-Report
    Step-ReportCached
    Step-Export
    $exitCode = Show-Summary
} catch {
    Write-Host ('Критическая ошибка: ' + $_.Exception.Message) -ForegroundColor Red
    Add-Result 'Сценарий' 'выполнить все шаги' (Get-Preview $_.Exception.Message) $false
    $exitCode = Show-Summary
} finally {
    if ($exitCode -eq 0) {
        Remove-Item -LiteralPath $script:TempDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
exit $exitCode
