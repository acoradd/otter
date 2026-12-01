curl ^"https://api.test/files/export.bin^" ^
  -X PUT ^
  -H ^"Content-Type: application/octet-stream^" ^
  --data-binary ^"@C:\data\export.bin^" ^
  -L --max-redirs 10 ^
  --max-time 30
