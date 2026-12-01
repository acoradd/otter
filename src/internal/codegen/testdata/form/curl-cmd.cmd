curl ^"https://api.test/login^" ^
  -X POST ^
  -H ^"Content-Type: application/x-www-form-urlencoded^" ^
  --data-raw ^"user=ada^&pass=p^%26ss+word^" ^
  --max-time 30
