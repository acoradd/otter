import requests

session = requests.Session()
session.max_redirects = 10
headers = {
    "Authorization": "Bearer tok'en\"x",
    "Accept": "*/*",
    "Accept-Encoding": "gzip, deflate, br",
}

response = session.request(
    "GET",
    "https://api.test/v1/users?page=2&q=a%20b",
    headers=headers,
    allow_redirects=True,
    timeout=30,
)
print(response.status_code, response.text)
