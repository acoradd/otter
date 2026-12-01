import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;

public class Request {
    public static void main(String[] args) throws Exception {
        String boundary = "----OtterBoundary";
        var form = new java.io.ByteArrayOutputStream();
        form.write(("--" + boundary + "\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\n" + "Ada" + "\r\n").getBytes("UTF-8"));
        form.write(("--" + boundary + "\r\nContent-Disposition: form-data; name=\"avatar\"; filename=\"me.png\"\r\nContent-Type: image/png\r\n\r\n").getBytes());
        form.write(Files.readAllBytes(Path.of("/home/ada/me.png")));
        form.write("\r\n".getBytes());
        form.write(("--" + boundary + "\r\nContent-Disposition: form-data; name=\"meta\"\r\nContent-Type: application/json\r\n\r\n" + "{\"a\":1}" + "\r\n").getBytes("UTF-8"));
        form.write(("--" + boundary + "--\r\n").getBytes());

        // HttpClient follows up to jdk.httpclient.redirects.retrylimit redirects (default 5).
        System.setProperty("jdk.httpclient.redirects.retrylimit", "10");
        HttpClient client = HttpClient.newBuilder()
            .followRedirects(HttpClient.Redirect.NORMAL)
            .build();
        HttpRequest request = HttpRequest.newBuilder()
            .uri(URI.create("https://api.test/upload"))
            .method("POST", HttpRequest.BodyPublishers.ofByteArray(form.toByteArray()))
            .timeout(Duration.ofMillis(60000))
            .header("X-Upload", "1")
            .header("Content-Type", "multipart/form-data; boundary=" + boundary)
            .build();
        HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());
        System.out.println(response.statusCode() + " " + response.body());
    }
}
