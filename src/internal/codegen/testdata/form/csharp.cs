using System.Net.Http;
using System.Net.Http.Headers;

var handler = new HttpClientHandler { AllowAutoRedirect = false };
using var client = new HttpClient(handler);
client.Timeout = TimeSpan.FromMilliseconds(30000);

var request = new HttpRequestMessage(new HttpMethod("POST"), "https://api.test/login");
request.Content = new StringContent("user=ada&pass=p%26ss+word");
request.Content.Headers.Remove("Content-Type");
request.Content.Headers.TryAddWithoutValidation("Content-Type", "application/x-www-form-urlencoded");

var response = await client.SendAsync(request);
Console.WriteLine($"{(int)response.StatusCode} {await response.Content.ReadAsStringAsync()}");
