const response = await fetch("https://api.test/login", {
  method: "POST",
  headers: {
    "Content-Type": "application/x-www-form-urlencoded",
  },
  body: "user=ada&pass=p%26ss+word",
  redirect: 'manual',
  signal: AbortSignal.timeout(30000),
});
console.log(response.status, await response.text());
