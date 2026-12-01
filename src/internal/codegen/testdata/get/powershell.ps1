$headers = @{
  'Authorization' = 'Bearer tok''en"x'
  'Accept' = '*/*'
  'Accept-Encoding' = 'gzip, deflate, br'
}
Invoke-WebRequest `
  -Uri 'https://api.test/v1/users?page=2&q=a%20b' `
  -Method 'GET' `
  -Headers $headers `
  -SkipHeaderValidation `
  -MaximumRedirection 10 `
  -TimeoutSec 30
