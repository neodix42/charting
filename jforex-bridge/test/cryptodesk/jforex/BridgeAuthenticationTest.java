package cryptodesk.jforex;

import com.dukascopy.api.*;
import com.dukascopy.api.system.*;
import com.dukascopy.api.impl.connect.AuthorizationClient.AuthorizationServerResponseCode;
import com.google.gson.*;
import java.nio.file.*;
import java.util.*;
import java.util.concurrent.atomic.*;
import static cryptodesk.jforex.BridgeTest.*;

/** Use the pinned SDK's real error strings, including its shifted server codes. */
final class BridgeAuthenticationTest {
    static void run() throws Exception {
        Path cache = Files.createTempDirectory("jforex-auth-offline-");
        try {
            for (AuthorizationServerResponseCode code : List.of(
                    AuthorizationServerResponseCode.AUTHENTICATION_AUTHORIZATION_ERROR,
                    AuthorizationServerResponseCode.BAD_CREDENTIALS,
                    AuthorizationServerResponseCode.ACCOUNT_LOCKED_ERROR,
                    AuthorizationServerResponseCode.ORIGIN_NOT_ALLOWED_ERROR)) {
                rejected(cache, new JFException(code.getError()), "authentication");
            }
            // The real server supplied 801. Use its recorded suffix without
            // calling fromValue, which permanently mutates the SDK enum code.
            var auth = AuthorizationServerResponseCode.AUTHENTICATION_AUTHORIZATION_ERROR;
            rejected(cache, new JFException(auth.getMessage() + ". Error: 801"), "authentication");
            rejected(cache, new JFAuthenticationException("fake-user never-log-secret fake-pin"), "authentication");
            rejected(cache, new java.io.IOException("Authentication failed, no server response."), "offline");
            rejected(cache, new JFException("fake-user never-log-secret fake-pin"), "offline");
            rejected(cache, new JFException("Authentication failed. ##Please check your login details.. Error: 801 fake-user never-log-secret"), "offline");
            rejected(cache, new JFException(AuthorizationServerResponseCode.SERVICE_UNAVAILABLE.getError()), "offline");
        } finally { Files.delete(cache); }
        System.out.println("JForex plain SDK authentication rejection, shifted codes and safe network errors passed");
    }

    private static void rejected(Path cache, Exception error, String kind) throws Exception {
        AtomicInteger connects = new AtomicInteger(), strategies = new AtomicInteger();
        IClient client = fake(IClient.class, (method, values) -> {
            if (method.equals("connect")) { connects.incrementAndGet(); throw error; }
            if (method.equals("startStrategy")) strategies.incrementAndGet();
            return null;
        });
        try (Bridge bridge = new Bridge(() -> client, ignored -> { })) {
            JsonObject login = request("connect");
            login.addProperty("username", "fake-user"); login.addProperty("password", "never-log-secret");
            login.addProperty("pin", "fake-pin"); login.addProperty("environment", "demo");
            login.addProperty("cacheDirectory", cache.toString());
            AtomicReference<JsonObject> reply = new AtomicReference<>();
            bridge.dispatch(login, reply::set);
            JsonObject response = reply.get();
            check(response != null && !response.get("ok").getAsBoolean(), "failed SDK connect returns a protocol error");
            JsonObject failure = response.getAsJsonObject("error");
            check(failure.get("kind").getAsString().equals(kind), "classify actual SDK login rejection: " + response);
            if (kind.equals("authentication"))
                check(failure.get("message").getAsString().contains("Settings") && failure.get("message").getAsString().contains("Test connection"), "login rejection explains recovery before Resume");
            check(!response.toString().contains("fake-user") && !response.toString().contains("never-log-secret") && !response.toString().contains("fake-pin"), "SDK diagnostics never disclose credentials or PIN");
            check(connects.get() == 1 && strategies.get() == 0, "rejected login cannot start data work or retry itself");
        }
    }
}
