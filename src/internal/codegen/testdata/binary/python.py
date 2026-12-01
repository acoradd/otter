import requests

session = requests.Session()
session.max_redirects = 10
headers = {
    "Content-Type": "application/octet-stream",
}
data = open("C:\\data\\export.bin", "rb")

response = session.request(
    "PUT",
    "https://api.test/files/export.bin",
    headers=headers,
    data=data,
    allow_redirects=True,
    timeout=30,
)
print(response.status_code, response.text)
