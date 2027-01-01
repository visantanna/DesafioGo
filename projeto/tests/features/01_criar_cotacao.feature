# language: pt
Funcionalidade: Criar uma cotação válida

  Cenário: Cotação válida (201)
    Dado uma cotação válida
    Quando envio a cotação
    Então recebo o status 201
    E a resposta repete os dados enviados e traz um ID
    E a cotação é publicada em "insurance-quote-received" sem os dados do cliente

  Cenário: Limites máximos são aceitos (201)
    Dado uma cotação válida, exceto por:
      | total_monthly_premium_amount | 100.74                                                                                        |
      | total_coverage_amount        | 1180000.00                                                                                    |
      | coverages                    | {"Incêndio": 500000.00, "Desastres naturais": 600000.00, "Responsabiliadade civil": 80000.00} |
    Quando envio a cotação
    Então recebo o status 201
    E a resposta repete os dados enviados e traz um ID

  Cenário: Prêmio mínimo é aceito (201)
    Dado uma cotação válida, exceto por:
      | total_monthly_premium_amount | 50.00 |
    Quando envio a cotação
    Então recebo o status 201
    E a resposta repete os dados enviados e traz um ID
