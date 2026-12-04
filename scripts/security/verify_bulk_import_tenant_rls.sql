-- Read-only verifier for the bulk-import tenant RLS boundary.
-- Does not modify database state or display tenant data / signing material.
DO $verify$
DECLARE
    v_table text;
    v_role oid;
    v_policy_count integer;
    v_column text;
    v_expected_select text[];
    v_expected_insert text[];
    v_expected_predicate text;
    v_actual_qual text;
    v_actual_check text;
BEGIN
    SELECT oid INTO v_role FROM pg_roles WHERE rolname = 'stonez_bulk_process_group';
    IF v_role IS NULL THEN RAISE EXCEPTION 'missing stonez_bulk_process_group'; END IF;
    IF EXISTS (
        SELECT 1 FROM pg_roles
         WHERE oid = v_role
           AND (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreatedb
                OR rolcreaterole OR NOT rolinherit)
    ) THEN
        RAISE EXCEPTION 'processing group role attributes are unsafe';
    END IF;
    IF to_regprocedure('stonez_internal.current_bulk_import_context()') IS NULL
       OR NOT has_function_privilege('stonez_bulk_process_group',
           'stonez_internal.current_bulk_import_context()', 'EXECUTE') THEN
        RAISE EXCEPTION 'verified context function is missing or inaccessible';
    END IF;

    -- The processing group itself must remain a leaf role. Worker logins
    -- may be members of this group, but it must not inherit parent-role rights.
    IF EXISTS (
        SELECT 1
          FROM pg_auth_members
         WHERE member = v_role
    ) THEN
        RAISE EXCEPTION 'processing group inherits an unexpected parent role';
    END IF;

    IF EXISTS (
        SELECT 1
          FROM pg_auth_members membership
          JOIN pg_roles member_role ON member_role.oid = membership.member
         WHERE membership.roleid = v_role
           AND membership.member <> (SELECT oid FROM pg_roles WHERE rolname = current_user)
           AND (NOT member_role.rolcanlogin OR member_role.rolsuper OR member_role.rolbypassrls
                OR member_role.rolcreatedb OR member_role.rolcreaterole
                OR membership.admin_option OR NOT membership.inherit_option OR membership.set_option)
    ) THEN
        RAISE EXCEPTION 'processing group has an unsafe worker login membership';
    END IF;
    IF EXISTS (
        SELECT 1
          FROM pg_auth_members processing_membership
          JOIN pg_auth_members additional_membership
            ON additional_membership.member = processing_membership.member
         WHERE processing_membership.roleid = v_role
           AND processing_membership.member <> (SELECT oid FROM pg_roles WHERE rolname = current_user)
           AND additional_membership.roleid <> v_role
    ) THEN
        RAISE EXCEPTION 'processing login has an additional role membership';
    END IF;

    FOR v_table IN SELECT unnest(ARRAY[
        'users','students','teacher_profiles','parent_profiles',
        'academic_sessions','school_classes','sections',
        'student_enrollments','guardian_relationships'
    ]) LOOP
        IF NOT EXISTS (
            SELECT 1 FROM pg_class c
             WHERE c.oid = to_regclass(format('public.%I', v_table))
               AND c.relrowsecurity AND NOT c.relforcerowsecurity
        ) THEN
            RAISE EXCEPTION 'RLS must be enabled and not forced on public.%', v_table;
        END IF;
        IF has_table_privilege('stonez_bulk_process_group', format('public.%I', v_table), 'UPDATE')
           OR has_table_privilege('stonez_bulk_process_group', format('public.%I', v_table), 'DELETE')
           OR has_table_privilege('stonez_bulk_process_group', format('public.%I', v_table), 'TRUNCATE')
           OR has_table_privilege('stonez_bulk_process_group', format('public.%I', v_table), 'REFERENCES')
           OR has_table_privilege('stonez_bulk_process_group', format('public.%I', v_table), 'TRIGGER') THEN
            RAISE EXCEPTION 'processing group has forbidden table privilege on public.%', v_table;
        END IF;
        IF NOT has_any_column_privilege('stonez_bulk_process_group', format('public.%I', v_table), 'SELECT') THEN
            RAISE EXCEPTION 'processing group has no SELECT columns on public.%', v_table;
        END IF;

        v_expected_select := CASE v_table
            WHEN 'users' THEN ARRAY['id','school_id','email','role']
            WHEN 'students' THEN ARRAY['id','school_id','admission_number']
            WHEN 'teacher_profiles' THEN ARRAY['id','school_id','staff_id']
            WHEN 'parent_profiles' THEN ARRAY['id','school_id','parent_identifier','user_id']
            WHEN 'academic_sessions' THEN ARRAY['id','school_id','name','status']
            WHEN 'school_classes' THEN ARRAY['id','school_id','name']
            WHEN 'sections' THEN ARRAY['id','school_id','class_id','name']
            WHEN 'student_enrollments' THEN ARRAY['id','school_id','student_id','academic_session_id','status']
            WHEN 'guardian_relationships' THEN ARRAY['id','school_id','guardian_user_id','student_id']
        END;
        FOREACH v_column IN ARRAY v_expected_select LOOP
            IF NOT has_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), v_column, 'SELECT') THEN
                RAISE EXCEPTION 'required SELECT privilege missing on public.%.%', v_table, v_column;
            END IF;
        END LOOP;
        FOR v_column IN
            SELECT attname FROM pg_attribute
             WHERE attrelid = to_regclass(format('public.%I',v_table))
               AND attnum > 0 AND NOT attisdropped
        LOOP
            IF has_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), v_column, 'SELECT')
               AND NOT (v_column = ANY(v_expected_select)) THEN
                RAISE EXCEPTION 'unexpected SELECT privilege on public.%.%', v_table, v_column;
            END IF;
            IF has_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), v_column, 'UPDATE') THEN
                RAISE EXCEPTION 'unexpected column UPDATE privilege on public.%.%', v_table, v_column;
            END IF;
            IF has_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), v_column, 'REFERENCES') THEN
                RAISE EXCEPTION 'unexpected column REFERENCES privilege on public.%.%', v_table, v_column;
            END IF;
        END LOOP;
        -- Normalize whitespace and grouping parentheses before matching the complete expression.
        -- Removing parentheses avoids pg_get_expr formatting differences; extra predicates,
        -- alternate functions, and OR branches remain visible and fail the anchored match.
        v_expected_predicate := CASE WHEN v_table = 'users'
            THEN 'school_idISNOTNULLANDEXISTSSELECT1FROMstonez_internal.current_bulk_import_contextctxjob_id,school_id,initiated_by,worker_id,lease_generation,expires_atWHEREctx.school_id=' || v_table || '.school_id'
            ELSE 'EXISTSSELECT1FROMstonez_internal.current_bulk_import_contextctxjob_id,school_id,initiated_by,worker_id,lease_generation,expires_atWHEREctx.school_id=' || v_table || '.school_id'
        END;

        SELECT qual, with_check INTO v_actual_qual, v_actual_check
          FROM pg_policies
         WHERE schemaname='public' AND tablename=v_table
           AND policyname = v_table || '_bulk_import_tenant_guard'
           AND permissive='RESTRICTIVE' AND cmd='ALL'
           AND roles = ARRAY['stonez_bulk_process_group'::name];

        IF v_actual_qual IS NULL OR v_actual_check IS NULL
           OR regexp_replace(v_actual_qual, '[[:space:]()]', '', 'g') <> v_expected_predicate
           OR regexp_replace(v_actual_check, '[[:space:]()]', '', 'g') <> v_expected_predicate THEN
            RAISE EXCEPTION 'restrictive tenant guard mismatch on public.%: expected=%, actual_qual=%, actual_check=%',
                v_table, v_expected_predicate, v_actual_qual, v_actual_check;
        END IF;
        IF NOT EXISTS (
            SELECT 1 FROM pg_policies
             WHERE schemaname='public' AND tablename=v_table
               AND policyname = v_table || '_bulk_import_tenant_select'
               AND permissive='PERMISSIVE' AND cmd='SELECT'
               AND roles = ARRAY['stonez_bulk_process_group'::name]
               AND regexp_replace(qual, '[[:space:]()]', '', 'g') = v_expected_predicate
        ) THEN
            RAISE EXCEPTION 'permissive SELECT policy is missing or malformed on public.%', v_table;
        END IF;
    END LOOP;

    IF has_table_privilege('stonez_bulk_process_group','public.users','INSERT')
       OR has_table_privilege('stonez_bulk_process_group','public.students','INSERT')
       OR has_table_privilege('stonez_bulk_process_group','public.teacher_profiles','INSERT')
       OR has_table_privilege('stonez_bulk_process_group','public.parent_profiles','INSERT')
       OR has_table_privilege('stonez_bulk_process_group','public.student_enrollments','INSERT')
       OR has_table_privilege('stonez_bulk_process_group','public.guardian_relationships','INSERT') THEN
        -- Table-level INSERT is intentionally not used; it must be column scoped.
        RAISE EXCEPTION 'processing group has broad table-level INSERT privilege';
    END IF;

    FOREACH v_table IN ARRAY ARRAY[
        'users','students','teacher_profiles','parent_profiles',
        'student_enrollments','guardian_relationships'
    ] LOOP
        v_expected_predicate := CASE WHEN v_table = 'users'
            THEN 'school_idISNOTNULLANDEXISTSSELECT1FROMstonez_internal.current_bulk_import_contextctxjob_id,school_id,initiated_by,worker_id,lease_generation,expires_atWHEREctx.school_id=' || v_table || '.school_id'
            ELSE 'EXISTSSELECT1FROMstonez_internal.current_bulk_import_contextctxjob_id,school_id,initiated_by,worker_id,lease_generation,expires_atWHEREctx.school_id=' || v_table || '.school_id'
        END;
        IF NOT EXISTS (
            SELECT 1 FROM pg_policies
             WHERE schemaname='public' AND tablename=v_table
               AND policyname = v_table || '_bulk_import_tenant_insert'
               AND permissive='PERMISSIVE' AND cmd='INSERT'
               AND roles = ARRAY['stonez_bulk_process_group'::name]
               AND regexp_replace(with_check, '[[:space:]()]', '', 'g') = v_expected_predicate
        ) THEN
            RAISE EXCEPTION 'permissive INSERT policy is missing or malformed on public.%', v_table;
        END IF;
        v_expected_insert := CASE v_table
            WHEN 'users' THEN ARRAY['id','school_id','name','email','password_hash','role','active']
            WHEN 'students' THEN ARRAY['id','school_id','user_id','admission_number','date_of_birth','gender','guardian_name','guardian_phone','guardian_email','enrollment_status','created_at','updated_at']
            WHEN 'teacher_profiles' THEN ARRAY['id','school_id','user_id','staff_id','phone','gender','employment_date','department','designation','subjects','classes','status','created_at','updated_at']
            WHEN 'parent_profiles' THEN ARRAY['id','school_id','user_id','parent_identifier','phone','address','occupation','created_at','updated_at']
            WHEN 'student_enrollments' THEN ARRAY['id','school_id','student_id','academic_session_id','class_id','section_id','status','enrolled_at','created_at','updated_at']
            WHEN 'guardian_relationships' THEN ARRAY['id','school_id','guardian_user_id','student_id','relationship','primary','active','created_at','updated_at']
        END;
        IF NOT has_any_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), 'INSERT') THEN
            RAISE EXCEPTION 'processing group has no INSERT columns on public.%', v_table;
        END IF;
        FOREACH v_column IN ARRAY v_expected_insert LOOP
            IF NOT has_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), v_column, 'INSERT') THEN
                RAISE EXCEPTION 'required INSERT privilege missing on public.%.%', v_table, v_column;
            END IF;
        END LOOP;
        FOR v_column IN
            SELECT attname FROM pg_attribute
             WHERE attrelid = to_regclass(format('public.%I',v_table))
               AND attnum > 0 AND NOT attisdropped
        LOOP
            IF has_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), v_column, 'INSERT')
               AND NOT (v_column = ANY(v_expected_insert)) THEN
                RAISE EXCEPTION 'unexpected INSERT privilege on public.%.%', v_table, v_column;
            END IF;
        END LOOP;
    END LOOP;

    FOREACH v_table IN ARRAY ARRAY['academic_sessions','school_classes','sections'] LOOP
        IF has_any_column_privilege('stonez_bulk_process_group', format('public.%I',v_table), 'INSERT') THEN
            RAISE EXCEPTION 'processing group unexpectedly has INSERT columns on read-only table public.%', v_table;
        END IF;
    END LOOP;

    IF EXISTS (
        SELECT 1 FROM pg_policies
         WHERE schemaname='public' AND tablename='users'
           AND policyname='users_bulk_import_tenant_guard'
           AND (qual NOT LIKE '%school_id IS NOT NULL%' OR with_check NOT LIKE '%school_id IS NOT NULL%')
    ) THEN
        RAISE EXCEPTION 'users restrictive guard does not exclude NULL-school platform users';
    END IF;

    RAISE NOTICE 'Bulk-import tenant RLS grants, restrictive guards, and policy inventory verified.';
END
$verify$;
