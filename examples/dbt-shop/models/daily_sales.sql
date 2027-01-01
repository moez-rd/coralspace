select
    (ordered_at at time zone 'UTC')::date as day,
    count(*) as orders,
    sum(total)::decimal(18, 2) as total
from {{ ref('order_totals') }}
where status <> 'cancelled'
group by all
order by day
