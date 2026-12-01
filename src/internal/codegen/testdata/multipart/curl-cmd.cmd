curl ^"https://api.test/upload^" ^
  -X POST ^
  -H ^"X-Upload: 1^" ^
  --form-string ^"name=Ada^" ^
  -F ^"avatar=@\^"/home/ada/me.png\^"^" ^
  -F ^"meta=^{\^"a\^":1^};type=application/json^" ^
  -L --max-redirs 10 ^
  --max-time 60
