Invoke-WebRequest `
  -Uri 'https://api.test/files/export.bin' `
  -Method 'PUT' `
  -ContentType 'application/octet-stream' `
  -InFile 'C:\data\export.bin' `
  -MaximumRedirection 10 `
  -TimeoutSec 30
