curl ^"https://api.test/v1/users^" ^
  -X POST ^
  -H ^"Authorization: Bearer tok'en\^"x^" ^
  -H ^"Accept: */*^" ^
  -H ^"Accept-Encoding: gzip, deflate, br^" ^
  -H ^"Content-Type: application/json^" ^
  --compressed ^
  --data-raw ^"^{^

  \^"name\^": \^"Ada \\\^"the\\\^" Lovelace\^",^

  \^"note\^": \^"it's $HOME ^& 100^% ^<ok^> \\ é\^"^

^}^" ^
  -L --max-redirs 5 ^
  --max-time 2.5
