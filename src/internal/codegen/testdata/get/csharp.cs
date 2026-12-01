using System.Net.Http;
using System.Net.Http.Headers;

var handler = new HttpClientHandler { AllowAutoRedirect = true, MaxAutomaticRedirections = 10 };
using var client = new HttpClient(handler);
client.Timeout = TimeSpan.FromMilliseconds(30000);

var request = new HttpRequestMessage(new HttpMethod("GET"), "https://api.test/v1/users?page=2&q=a%20b");
request.Headers.TryAddWithoutValidation("Authorization", "Bearer tok'en\"x");
request.Headers.TryAddWithoutValidation("Accept", "*/*");
request.Headers.TryAddWithoutValidation("Accept-Encoding", "gzip, deflate, br");

var response = await client.SendAsync(request);
Console.WriteLine($"{(int)response.StatusCode} {await response.Content.ReadAsStringAsync()}");
