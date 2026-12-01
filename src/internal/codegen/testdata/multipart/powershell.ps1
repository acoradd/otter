$headers = @{
  'X-Upload' = '1'
}
$form = @{
  'name' = 'Ada'
  'avatar' = Get-Item -LiteralPath '/home/ada/me.png'
  'meta' = '{"a":1}'
}
Invoke-WebRequest `
  -Uri 'https://api.test/upload' `
  -Method 'POST' `
  -Headers $headers `
  -SkipHeaderValidation `
  -Form $form `
  -MaximumRedirection 10 `
  -TimeoutSec 60
