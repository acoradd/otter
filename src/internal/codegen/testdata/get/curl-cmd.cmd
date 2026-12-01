curl ^"https://api.test/v1/users?page=2^&q=a^%20b^" ^
  -H ^"Authorization: Bearer tok'en\^"x^" ^
  -H ^"Accept: */*^" ^
  -H ^"Accept-Encoding: gzip, deflate, br^" ^
  --compressed ^
  -L --max-redirs 10 ^
  --max-time 30
