param(
    [string]$IdentityKey = 'sales-user',
    [switch]$List,
    [switch]$ReturnTokens,
    [string]$BaseUrl = 'http://localhost:18180'
)

$ErrorActionPreference = 'Stop'
$operatorFile = Join-Path $env:TEMP 'weknora-acl-step2-deploy/settings/operator.token'
$gate = @{ 'X-WeKnora-Document-Test-Token' = (Get-Content -LiteralPath $operatorFile -Raw).Trim() }
$authUrl = "$BaseUrl/api/v1/auth"

if ($List) {
    (Invoke-RestMethod -Method Get -Uri "$authUrl/test-identities" -Headers $gate).data
    return
}

$login = Invoke-RestMethod -Method Post -Uri "$authUrl/test-login" -Headers $gate -ContentType 'application/json' -Body (
    @{ identity_key = $IdentityKey } | ConvertTo-Json -Compress
)
if ($ReturnTokens) {
    $login
    return
}

$me = Invoke-RestMethod -Method Get -Uri "$authUrl/me" -Headers @{ Authorization = "Bearer $($login.token)" }
$me.data.document_test_identity
