using System.Net.Http;
using System.Net.Http.Headers;

var handler = new HttpClientHandler { AllowAutoRedirect = true, MaxAutomaticRedirections = 10 };
using var client = new HttpClient(handler);
client.Timeout = TimeSpan.FromMilliseconds(60000);

var request = new HttpRequestMessage(new HttpMethod("POST"), "https://api.test/upload");
request.Headers.TryAddWithoutValidation("X-Upload", "1");
var form = new MultipartFormDataContent();
form.Add(new StringContent("Ada"), "name");
var file = new StreamContent(File.OpenRead("/home/ada/me.png"));
file.Headers.ContentType = MediaTypeHeaderValue.Parse("image/png");
form.Add(file, "avatar", "me.png");
form.Add(new StringContent("{\"a\":1}"), "meta");
request.Content = form;

var response = await client.SendAsync(request);
Console.WriteLine($"{(int)response.StatusCode} {await response.Content.ReadAsStringAsync()}");
