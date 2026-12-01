import requests

session = requests.Session()
headers = {
    "Content-Type": "application/x-www-form-urlencoded",
}
data = "user=ada&pass=p%26ss+word".encode()

response = session.request(
    "POST",
    "https://api.test/login",
    headers=headers,
    data=data,
    allow_redirects=False,
    timeout=30,
)
print(response.status_code, response.text)
