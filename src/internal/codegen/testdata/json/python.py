import requests

session = requests.Session()
session.max_redirects = 5
headers = {
    "Authorization": "Bearer tok'en\"x",
    "Accept": "*/*",
    "Accept-Encoding": "gzip, deflate, br",
    "Content-Type": "application/json",
}
data = "{\n  \"name\": \"Ada \\\"the\\\" Lovelace\",\n  \"note\": \"it's $HOME & 100% <ok> \\\\ é\"\n}".encode()

response = session.request(
    "POST",
    "https://api.test/v1/users",
    headers=headers,
    data=data,
    allow_redirects=True,
    timeout=2.5,
)
print(response.status_code, response.text)
