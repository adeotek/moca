# A scripted openai-completions provider for win-test.ps1: it answers the S3
# scenario with a fixed sequence — read out.txt, edit out.txt, then a one-word
# answer — so the check that "a held lock refuses before dispatch" is decided by
# the engine, not by whatever a live model chooses to do today.
#
# Why this exists: driving S3 with a real model measured 30k-180k prompt tokens
# for the same three steps, because the model retries a refusal and then writes
# an essay about it, and the check's pass/fail depended on it choosing to edit at
# all. A scripted provider makes it one request per step, costs nothing, and
# cannot wander.
#
# TcpListener, not HttpListener: HttpListener needs a URL ACL that a
# non-elevated account cannot add, and this harness must run unattended.
param([int]$Port)

$ErrorActionPreference = "Stop"

$toolCall = {
  param($name, $argsObj)
  # `arguments` is a JSON *string* inside the chunk, not an object: hand-building
  # the chunk put a raw object there and moca rejected the stream ("bad chunk:
  # cannot unmarshal object into ... arguments of type string").
  $argsJson = $argsObj | ConvertTo-Json -Compress -Depth 8
  [ordered]@{
    choices = @(
      [ordered]@{ delta = [ordered]@{ tool_calls = @([ordered]@{ index = 0; id = "call_0"; function = [ordered]@{ name = $name; arguments = $argsJson } }) } }
      [ordered]@{ delta = [ordered]@{}; finish_reason = "tool_calls" }
    )
  } | ConvertTo-Json -Compress -Depth 12
}
$textStep = [ordered]@{
  choices = @([ordered]@{ delta = [ordered]@{ content = "REFUSED" }; finish_reason = "stop" })
} | ConvertTo-Json -Compress -Depth 8

$steps = @(
  (& $toolCall "read" ([ordered]@{ path = "out.txt" })),
  (& $toolCall "edit" ([ordered]@{ path = "out.txt"; old_string = "hello"; new_string = "hello`nworld" })),
  $textStep
)
$next = 0

$listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, $Port)
$listener.Start()
try {
  while ($true) {
    $client = $listener.AcceptTcpClient()
    try {
      $stream = $client.GetStream()
      # Headers end at a blank line; the request body is not needed, so it is
      # drained only as far as the header terminator.
      $sb = New-Object System.Text.StringBuilder
      $buffer = New-Object byte[] 8192
      while ($sb.ToString() -notmatch "`r`n`r`n") {
        $n = $stream.Read($buffer, 0, $buffer.Length)
        if ($n -le 0) { break }
        [void]$sb.Append([System.Text.Encoding]::ASCII.GetString($buffer, 0, $n))
      }
      $request = $sb.ToString()

      # A readiness probe connects and closes without a request; answering it
      # would write to a dead socket and, under Stop, end the server.
      if ($request -match '^(GET|POST) ') {
        if ($request -match '^GET ') {
          $body = '{"object":"list","data":[{"id":"scripted","object":"model"}]}'
          $type = 'application/json'
        } else {
          $step = if ($next -lt $steps.Count) { $steps[$next] } else { $textStep }
          $next++
          $body = "data: $step`n`ndata: {`"choices`":[],`"usage`":{`"prompt_tokens`":10,`"completion_tokens`":5}}`n`ndata: [DONE]`n`n"
          $type = 'text/event-stream'
        }

        $bytes = [System.Text.Encoding]::UTF8.GetBytes($body)
        $head = "HTTP/1.1 200 OK`r`nContent-Type: $type`r`nContent-Length: $($bytes.Length)`r`nConnection: close`r`n`r`n"
        $headBytes = [System.Text.Encoding]::ASCII.GetBytes($head)
        $stream.Write($headBytes, 0, $headBytes.Length)
        $stream.Write($bytes, 0, $bytes.Length)
        $stream.Flush()
      }
    } catch {
      # One failed connection (a probe that vanished mid-write) must not stop
      # the server: moca retries, and every retry would find the port closed.
    } finally { $client.Close() }
  }
} finally { $listener.Stop() }
