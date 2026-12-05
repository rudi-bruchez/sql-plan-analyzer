/* Batch with comments between statements */
-- first: a parameterized lookup
SELECT Amount FROM dbo.Orders WHERE OrderId = 42;

/* second: an aggregate
   spanning lines */
SELECT CustomerId, COUNT(*) AS N FROM dbo.Orders WHERE CustomerId BETWEEN 10 AND 20 GROUP BY CustomerId;
-- third
SELECT TOP (5) OrderId, Amount FROM dbo.Orders ORDER BY Amount DESC;
