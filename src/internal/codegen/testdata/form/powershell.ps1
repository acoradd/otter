Invoke-WebRequest `
  -Uri 'https://api.test/login' `
  -Method 'POST' `
  -ContentType 'application/x-www-form-urlencoded' `
  -Body 'user=ada&pass=p%26ss+word' `
  -MaximumRedirection 0 `
  -SkipHttpErrorCheck `
  -TimeoutSec 30
