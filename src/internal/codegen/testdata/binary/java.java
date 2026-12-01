import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;

public class Request {
    public static void main(String[] args) throws Exception {
        // HttpClient follows up to jdk.httpclient.redirects.retrylimit redirects (default 5).
        System.setProperty("jdk.httpclient.redirects.retrylimit", "10");
        HttpClient client = HttpClient.newBuilder()
            .followRedirects(HttpClient.Redirect.NORMAL)
            .build();
        HttpRequest request = HttpRequest.newBuilder()
            .uri(URI.create("https://api.test/files/export.bin"))
            .method("PUT", HttpRequest.BodyPublishers.ofFile(Path.of("C:\\data\\export.bin")))
            .timeout(Duration.ofMillis(30000))
            .header("Content-Type", "application/octet-stream")
            .build();
        HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());
        System.out.println(response.statusCode() + " " + response.body());
    }
}
