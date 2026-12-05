# anacrolix/torrent v1.64.0

Cópia local do código Go usado para compilar o motor, sob a licença original em `LICENSE`. A versão no `go.mod` identifica a origem do código.

A COR-8 acrescenta `Client.SetTransferRateLimits`. Os leitores do cliente e dos web seeds padrão usam uma nova reserva quando o limite muda. Nas conexões de envio, a troca cancela o timer de tentativa do limite antigo e acorda o escritor. Cada direção mantém seu burst fixo desde a criação do cliente. Os usos da biblioteca sem `DynamicRateLimits` continuam usando a configuração original.
