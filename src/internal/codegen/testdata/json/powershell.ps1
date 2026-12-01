$headers = @{
  'Authorization' = 'Bearer tok''en"x'
  'Accept' = '*/*'
  'Accept-Encoding' = 'gzip, deflate, br'
}
Invoke-WebRequest `
  -Uri 'https://api.test/v1/users' `
  -Method 'POST' `
  -Headers $headers `
  -SkipHeaderValidation `
  -ContentType 'application/json' `
  -Body '{
  "name": "Ada \"the\" Lovelace",
  "note": "it''s $HOME & 100% <ok> \\ é"
}' `
  -MaximumRedirection 5 `
  -TimeoutSec 3
